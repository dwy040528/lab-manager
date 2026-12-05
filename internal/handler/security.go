package handler

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"lab-manager/internal/model"
	"lab-manager/internal/service"
)

const sessionCookie = "lab_session"
const sessionDuration = 12 * time.Hour

var (
	errSession          = errors.New("请先登录")
	errPassword         = errors.New("密码错误")
	errPasswordRequired = errors.New("请先设置新密码")
	errConflict         = errors.New("用户名或资源已被占用")
	errLimit            = errors.New("尝试次数过多，请稍后再试")
	errCredentials      = errors.New("账号或密码错误")
	errFormat           = errors.New("请求参数无效")
)

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func secret(size int) (string, error) {
	data := make([]byte, size)
	_, err := rand.Read(data)
	return base64.RawURLEncoding.EncodeToString(data), err
}

func securityError(c *gin.Context, err error) {
	status, message, code := 400, err.Error(), ""
	var databaseError interface{ Code() int }
	switch {
	case errors.Is(err, errSession), errors.Is(err, errCredentials):
		status = 401
	case errors.Is(err, errPasswordRequired):
		status, code = 403, "PASSWORD_CHANGE_REQUIRED"
	case errors.Is(err, service.ErrForbidden), errors.Is(err, service.ErrProtectedAdmin):
		status = 403
	case errors.Is(err, errConflict), errors.Is(err, service.ErrBound), errors.Is(err, errDictionaryDuplicate), errors.Is(err, errDictionaryReferenced):
		status = 409
	case errors.Is(err, errLimit):
		status = 429
		c.Header("Retry-After", "900")
	case errors.Is(err, gorm.ErrRecordNotFound):
		status, message = 404, "记录不存在"
	case errors.As(err, &databaseError):
		status, message = 500, "数据库操作失败，请重试"
	}
	c.JSON(status, gin.H{"error": message, "code": code})
}

func readJSON(c *gin.Context, dst any) error {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	d := json.NewDecoder(c.Request.Body)
	d.DisallowUnknownFields()
	if d.Decode(dst) != nil || d.Decode(new(any)) != io.EOF {
		return errFormat
	}
	return nil
}

func (s *Server) requestOrigin(c *gin.Context) bool {
	origin := s.PublicOrigin
	if origin == "" {
		scheme := "http"
		if c.Request.TLS != nil {
			scheme = "https"
		}
		origin = scheme + "://" + c.Request.Host
	}
	return c.GetHeader("Origin") == origin
}

func (s *Server) session(c *gin.Context, db *gorm.DB) (model.Account, string, error) {
	var a model.Account
	token, err := c.Cookie(sessionCookie)
	if err != nil || len(token) != 43 {
		return a, "", errSession
	}
	err = db.Model(&model.Account{}).
		Joins("JOIN sessions ON sessions.admin_id = admins.id").
		Where("sessions.digest = ? AND sessions.expires > ? AND admins.enabled = 1", digest(token), time.Now().Unix()).
		Take(&a).Error
	if err == nil {
		err = service.CheckIdentity(db, a)
	}
	if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, service.ErrInactive) {
		err = errSession
	}
	return a, digest("csrf:" + token), err
}

func (s *Server) requireSession(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	a, csrf, err := s.session(c, s.Service.DB)
	if err != nil {
		securityError(c, err)
		c.Abort()
		return
	}
	switch c.Request.Method {
	case "GET", "HEAD", "OPTIONS":
	default:
		if !s.requestOrigin(c) || subtle.ConstantTimeCompare([]byte(csrf), []byte(c.GetHeader("X-CSRF-Token"))) != 1 {
			c.AbortWithStatusJSON(403, gin.H{"error": "请求来源或 CSRF 校验失败"})
			return
		}
	}
	c.Set("account", a)
	c.Set("csrf", csrf)
	c.Next()
}

func actor(c *gin.Context) model.Account { return c.MustGet("account").(model.Account) }

func (s *Server) cookie(c *gin.Context, token string, age int) {
	http.SetCookie(c.Writer, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true, Secure: c.Request.TLS != nil || strings.HasPrefix(s.PublicOrigin, "https://"), SameSite: http.SameSiteStrictMode, MaxAge: age})
}

func limitKeys(c *gin.Context, action, subject string) []string {
	return []string{action + ":ip:" + digest(c.ClientIP()), action + ":subject:" + digest(subject)}
}

func loadLimits(tx *gorm.DB, keys []string, threshold []int) ([]model.LoginLimit, error) {
	now := time.Now().Unix()
	if err := tx.Where("until <= ?", now).Delete(&model.LoginLimit{}).Error; err != nil {
		return nil, err
	}
	limits := make([]model.LoginLimit, len(keys))
	for i, key := range keys {
		limit := &limits[i]
		err := tx.Take(limit, "key = ?", key).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			*limit = model.LoginLimit{Key: key, Until: now + 900}
		} else if err != nil {
			return nil, err
		}
		if limit.Failures >= threshold[i] {
			return nil, errLimit
		}
	}
	return limits, nil
}

func chargeLimits(tx *gorm.DB, limits []model.LoginLimit) error {
	for i := range limits {
		limits[i].Failures++
		if err := tx.Save(&limits[i]).Error; err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) reserveAttempt(c *gin.Context, action, subject string, ip, perSubject int) error {
	return s.Service.DB.Transaction(func(tx *gorm.DB) error {
		limits, err := loadLimits(tx, limitKeys(c, action, subject), []int{ip, perSubject})
		if err != nil {
			return err
		}
		return chargeLimits(tx, limits)
	})
}

func checkPassword(hash, password string) bool {
	return len(password) <= 72 && bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func (s *Server) login(c *gin.Context) {
	if !s.requestOrigin(c) {
		securityError(c, service.ErrForbidden)
		return
	}
	var req struct{ Username, Password string }
	if err := readJSON(c, &req); err != nil {
		securityError(c, err)
		return
	}
	username := strings.TrimSpace(req.Username)
	if username == "" || len(username) > 128 || len(req.Password) > 72 {
		securityError(c, errFormat)
		return
	}
	token, err := secret(32)
	if err != nil {
		c.Status(500)
		return
	}
	var a model.Account
	var profile service.Identity
	failed := false
	err = s.Service.DB.Transaction(func(tx *gorm.DB) error {
		keys := limitKeys(c, "login", username)
		limits, err := loadLimits(tx, keys, []int{5, 5})
		if err != nil {
			return err
		}
		err = tx.Take(&a, "username = ? AND enabled = 1", username).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		hash := a.PasswordHash
		if hash == "" {
			hash = "$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy"
		}
		valid := checkPassword(hash, req.Password) && a.ID != 0
		if valid {
			err = service.CheckIdentity(tx, a)
			if errors.Is(err, service.ErrInactive) {
				valid = false
			} else if err != nil {
				return err
			}
		}
		if !valid {
			failed = true
			if err := chargeLimits(tx, limits); err != nil {
				return err
			}
			return tx.Create(&model.Audit{Actor: username, Module: "auth", Action: "login", Result: "failure"}).Error
		}
		if a.IdentityID != nil {
			profile, err = service.LookupIdentity(tx, a.IdentityType, *a.IdentityID)
			if err != nil {
				return err
			}
		}
		now := time.Now().UTC()
		if err := tx.Model(&a).UpdateColumn("last_login_at", now).Error; err != nil {
			return err
		}
		if err := tx.Where("key = ?", keys[1]).Delete(&model.LoginLimit{}).Error; err != nil {
			return err
		}
		if err := tx.Where("expires <= ?", now.Unix()).Delete(&model.Session{}).Error; err != nil {
			return err
		}
		if old, err := c.Cookie(sessionCookie); err == nil {
			if err = tx.Delete(&model.Session{}, "digest = ?", digest(old)).Error; err != nil {
				return err
			}
		}
		return tx.Create(&model.Session{Digest: digest(token), AccountID: a.ID, Expires: now.Add(sessionDuration).Unix()}).Error
	})
	if err != nil {
		securityError(c, err)
		return
	}
	if failed {
		securityError(c, errCredentials)
		return
	}
	s.cookie(c, token, int(sessionDuration.Seconds()))
	c.Header("Cache-Control", "no-store")
	c.JSON(200, sessionData(a, profile.Name, digest("csrf:"+token)))
}

func (s *Server) securityRoutes(api *gin.RouterGroup, authenticated *gin.RouterGroup) {
	api.POST("/auth/login", s.login)
	api.POST("/auth/register", s.register)
	authenticated.GET("/auth/session", s.sessionInfo)
	authenticated.POST("/auth/logout", s.logout)
	authenticated.POST("/auth/password", s.changePassword)
}

func (s *Server) sessionInfo(c *gin.Context) {
	a := actor(c)
	var name string
	if a.IdentityID != nil {
		p, err := service.LookupIdentity(s.Service.DB, a.IdentityType, *a.IdentityID)
		if err != nil {
			securityError(c, err)
			return
		}
		name = p.Name
	}
	c.JSON(200, sessionData(a, name, c.GetString("csrf")))
}

func (s *Server) logout(c *gin.Context) {
	token, _ := c.Cookie(sessionCookie)
	if err := s.Service.DB.Delete(&model.Session{}, "digest = ?", digest(token)).Error; err != nil {
		c.Status(500)
		return
	}
	s.cookie(c, "", -1)
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) write(c *gin.Context, entry *model.Audit, operation func(*gorm.DB, model.Account) error) error {
	err := s.Service.DB.Transaction(func(tx *gorm.DB) error {
		a, _, err := s.session(c, tx)
		if err != nil {
			return err
		}
		entry.ActorID, entry.Actor, entry.Role = a.ID, a.Username, a.Role
		if err := currentPermission(c, a); err != nil {
			return err
		}
		if err := operation(tx, a); err != nil {
			return err
		}
		entry.Result = "success"
		return tx.Create(entry).Error
	})
	if err != nil {
		s.auditFailure(c, entry)
	}
	return err
}

func (s *Server) auditFailure(c *gin.Context, entry *model.Audit) {
	if entry.ActorID == 0 {
		a := actor(c)
		entry.ActorID, entry.Actor, entry.Role = a.ID, a.Username, a.Role
	}
	entry.ID, entry.Count, entry.Result, entry.After = 0, 0, "failure", ""
	if err := s.Service.DB.Create(entry).Error; err != nil {
		_ = c.Error(err)
	}
}
