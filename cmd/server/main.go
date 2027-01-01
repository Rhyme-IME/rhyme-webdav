// server 是 WebDAV 服务，带网页界面。
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Rhyme-IME/rhyme-webdav/internal/server"
	"github.com/Rhyme-IME/rhyme-webdav/web"
)

const minPasswordLength = 8

func main() {
	address := env("LISTEN_ADDR", ":8080")
	run := serve
	// 镜像里没有 shell 和 curl，健康检查由程序自己完成。
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		run = healthcheck
	}
	if err := run(address); err != nil {
		slog.Error("退出", "error", err)
		os.Exit(1)
	}
}

func serve(address string) error {
	password := os.Getenv("DAV_PASSWORD")
	if len(password) < minPasswordLength {
		return fmt.Errorf("DAV_PASSWORD 至少需要 %d 个字符", minPasswordLength)
	}
	handler, err := server.New(server.Config{
		DataDir: env("DATA_DIR", "/data"), Username: env("DAV_USERNAME", "rime"), Password: password,
		FailureDelay: time.Second, UI: web.Files(),
	})
	if err != nil {
		return fmt.Errorf("数据目录不可用：%w", err)
	}
	defer handler.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go handler.RunBackups(ctx)
	httpServer := &http.Server{
		Addr: address, Handler: handler,
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 10 * time.Minute,
		WriteTimeout: 10 * time.Minute, IdleTimeout: 2 * time.Minute,
	}
	httpServer.RegisterOnShutdown(handler.StopWaiting)
	failed := make(chan error, 1)
	go func() { failed <- httpServer.ListenAndServe() }()
	slog.Info("已启动", "address", address)
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	// 等待正在进行的上传完成，时间要短于 Docker 默认的 10 秒强制结束。
	timeout, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return httpServer.Shutdown(timeout)
}

func healthcheck(address string) error {
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	client := http.Client{Timeout: 3 * time.Second}
	response, err := client.Get("http://" + net.JoinHostPort("127.0.0.1", port) + server.HealthPath)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		return errors.New("健康检查返回 " + response.Status)
	}
	return nil
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
