package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/production"
)

func main() {
	os.Exit(run())
}

func run() int {
	username := flag.String("username", "admin", "administrator username")
	email := flag.String("email", "", "new administrator email")
	stdin := flag.Bool("password-stdin", false, "read password from standard input")
	reset := flag.Bool("reset-password", false, "reset password for an existing active super administrator")
	migrate := flag.String("migrate-dir", "", "apply numbered migrations from this directory before admin initialization")
	migrateOnly := flag.Bool("migrate-only", false, "apply migrations and exit without creating an administrator")
	flag.Parse()
	if flag.NArg() != 0 || (*migrateOnly && *migrate == "") {
		fmt.Fprintln(os.Stderr, "invalid arguments; see initadmin -h")
		return 2
	}
	password := ""
	if !*migrateOnly {
		if *stdin {
			data, err := io.ReadAll(io.LimitReader(os.Stdin, 4097))
			if err != nil || len(data) > 4096 {
				fmt.Fprintln(os.Stderr, "failed to read password")
				return 2
			}
			password = strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
			for i := range data {
				data[i] = 0
			}
		} else {
			password = os.Getenv("INITADMIN_PASSWORD")
			if password == "" {
				password = os.Getenv("BOOTSTRAP_ADMIN_PASSWORD")
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	db, err := production.Open(ctx, production.DSNFromEnvironment())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	pool, err := db.DB()
	if err != nil {
		fmt.Fprintln(os.Stderr, "open database pool failed")
		return 1
	}
	defer pool.Close()
	if *migrate != "" {
		if err := production.Migrate(ctx, db, *migrate); err != nil {
			fmt.Fprintln(os.Stderr, "migration failed:", err)
			return 1
		}
		fmt.Println("数据库迁移完成")
	}
	if *migrateOnly {
		return 0
	}
	result, err := production.EnsureAdmin(ctx, db, production.AdminOptions{
		Username: *username, Email: *email, Password: password, ResetPassword: *reset,
	})
	if errors.Is(err, production.ErrPasswordRequired) {
		fmt.Fprintln(os.Stderr, "请通过 --password-stdin 或 INITADMIN_PASSWORD 提供密码")
		return 3
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "administrator initialization failed:", err)
		return 1
	}
	fmt.Printf("管理员初始化完成：id=%d created=%t password_reset=%t\n",
		result.ID, result.Created, result.PasswordReset)
	return 0
}
