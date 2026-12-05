package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"os"
	"strings"
)

type Config struct {
	Address        string   `json:"address"`
	Database       string   `json:"database"`
	PublicOrigin   string   `json:"publicOrigin"`
	TrustedProxies []string `json:"trustedProxies"`
}

func parseStartupConfig(flags *flag.FlagSet, args []string) (Config, bool, string, error) {
	file := flags.String("config", "config.json", "配置文件路径")
	initAdmin := flags.Bool("init-admin", false, "在终端初始化负责人")
	adminUsername := flags.String("admin-username", "admin", "负责人用户名")
	address := flags.String("address", "", "服务监听地址，与 -database 同时指定时跳过配置文件")
	database := flags.String("database", "", "SQLite 数据库路径")
	publicOrigin := flags.String("public-origin", "", "浏览器访问的公开来源")
	trustedProxies := flags.String("trusted-proxies", "", "逗号分隔的可信代理 IP 或 CIDR")
	if err := flags.Parse(args); err != nil {
		return Config{}, false, "", err
	}

	var cfg Config
	if strings.TrimSpace(*address) != "" && strings.TrimSpace(*database) != "" {
		cfg = Config{Address: *address, Database: *database, PublicOrigin: *publicOrigin}
		if strings.TrimSpace(*trustedProxies) != "" {
			cfg.TrustedProxies = strings.Split(*trustedProxies, ",")
			for i, proxy := range cfg.TrustedProxies {
				cfg.TrustedProxies[i] = strings.TrimSpace(proxy)
			}
		}
	} else {
		cfg = Config{Address: ":8080", Database: "data/lab.db"}
		data, err := os.ReadFile(*file)
		if err != nil {
			return Config{}, false, "", fmt.Errorf("无法读取配置文件 %q，请检查路径或同时指定 -address 和 -database: %w", *file, err)
		}
		if err := json.Unmarshal(data, &cfg); err != nil {
			return Config{}, false, "", fmt.Errorf("配置文件 %q 格式错误: %w", *file, err)
		}
	}
	return cfg, *initAdmin, *adminUsername, cfg.validate()
}

func (cfg Config) validate() error {
	if _, port, err := net.SplitHostPort(cfg.Address); err != nil || port == "" {
		return fmt.Errorf("监听地址 %q 无效，应为主机:端口", cfg.Address)
	}
	if strings.TrimSpace(cfg.Database) == "" {
		return fmt.Errorf("数据库路径不能为空")
	}
	if !validOrigin(cfg.PublicOrigin) {
		return fmt.Errorf("publicOrigin 配置无效，应为完整的 HTTP 或 HTTPS 来源")
	}
	for _, proxy := range cfg.TrustedProxies {
		if _, _, err := net.ParseCIDR(proxy); err != nil && net.ParseIP(proxy) == nil {
			return fmt.Errorf("可信代理 %q 无效，应为 IP 或 CIDR", proxy)
		}
	}
	return nil
}
