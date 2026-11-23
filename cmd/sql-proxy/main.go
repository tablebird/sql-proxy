package main

import (
	"flag"
	"os"
	"os/signal"
	"syscall"
	"time"

	"sql-proxy/internal/backend"
	"sql-proxy/internal/config"
	"sql-proxy/internal/proxy"
	"sql-proxy/internal/sqlfunc"
	"sql-proxy/internal/store"

	"github.com/sirupsen/logrus"
)

func main() {
	configPath := flag.String("config", "config.yaml", "path to config file")
	flag.Parse()

	if err := config.Load(*configPath); err != nil {
		logrus.Fatalf("load config failed: %v", err)
	}

	logrus.Info("starting sql-proxy...")

	store.InitRedis(&config.AppConfig.Redis)

	backendClient := backend.NewClient(&config.AppConfig.Backend)

	functionRegistry := sqlfunc.NewRegistry()
	for function, webhookConfig := range config.AppConfig.SQLFunctions {
		webhook, err := sqlfunc.NewWebhook(
			webhookConfig.URL,
			time.Duration(webhookConfig.Timeout)*time.Second,
			webhookConfig.Headers,
		)
		if err != nil {
			logrus.Fatalf("configure webhook for SQL function %q failed: %v", function, err)
		}
		if webhook == nil {
			logrus.Fatalf("webhook URL for SQL function %q is required", function)
		}
		if err := functionRegistry.Register(function, webhook); err != nil {
			logrus.Fatalf("register SQL function %q failed: %v", function, err)
		}
	}

	srv := proxy.NewServerWithFunctionRegistry(&config.AppConfig.MySQLServer, backendClient, functionRegistry)

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Start()
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-errCh:
		if err != nil {
			logrus.Fatalf("server error: %v", err)
		}
	case sig := <-sigCh:
		logrus.Infof("received signal: %v, shutting down...", sig)
		if err := srv.Stop(); err != nil {
			logrus.Errorf("stop server error: %v", err)
		}
	}

	logrus.Info("sql-proxy stopped")
}
