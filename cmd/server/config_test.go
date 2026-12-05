package main

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStartupConfigSelection(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	const fileConfig = `{"address":"127.0.0.1:8081","database":"file.db"}`
	for path, data := range map[string]string{
		"config.json": fileConfig,
		"custom.json": `{"database":"custom.db"}`,
		"broken.json": "{",
	} {
		if err := os.WriteFile(filepath.Join(dir, path), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		name, address, database, errorText string
		args                               []string
	}{
		{name: "default file", address: "127.0.0.1:8081", database: "file.db"},
		{name: "partial flags", args: []string{"-address", "bad", "-public-origin", "bad"}, address: "127.0.0.1:8081", database: "file.db"},
		{name: "custom file", args: []string{"-config", "custom.json"}, address: ":8080", database: "custom.db"},
		{name: "invalid file", args: []string{"-config", "broken.json"}, errorText: "格式错误"},
		{name: "missing file", args: []string{"-config", "missing.json", "-database", "cli.db"}, errorText: "同时指定 -address 和 -database"},
		{name: "invalid complete flags", args: []string{"-address", "bad", "-database", "cli.db"}, errorText: "监听地址"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, _, _, err := parseStartupConfig(flag.NewFlagSet(tc.name, flag.ContinueOnError), tc.args)
			if tc.errorText != "" {
				if err == nil || !strings.Contains(err.Error(), tc.errorText) {
					t.Fatalf("got error %v, want %q", err, tc.errorText)
				}
				return
			}
			if err != nil || cfg.Address != tc.address || cfg.Database != tc.database {
				t.Fatalf("unexpected config %+v, error %v", cfg, err)
			}
		})
	}

	for _, path := range []string{"config.json", "missing.json", "broken.json"} {
		t.Run("complete flags skip "+path, func(t *testing.T) {
			args := []string{"-config", path, "-address", "127.0.0.1:8082", "-database", "cli.db", "-public-origin", "https://lab.example.org", "-trusted-proxies", "127.0.0.1, ::1/128", "-init-admin", "-admin-username", "owner"}
			cfg, initAdmin, username, err := parseStartupConfig(flag.NewFlagSet(path, flag.ContinueOnError), args)
			if err != nil || cfg.Address != "127.0.0.1:8082" || cfg.Database != "cli.db" || cfg.PublicOrigin != "https://lab.example.org" ||
				strings.Join(cfg.TrustedProxies, ",") != "127.0.0.1,::1/128" || !initAdmin || username != "owner" {
				t.Fatalf("unexpected config %+v, initAdmin %t, username %q, error %v", cfg, initAdmin, username, err)
			}
		})
	}
}
