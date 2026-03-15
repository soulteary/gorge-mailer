package main

import (
	"fmt"
	"os"

	"github.com/soulteary/gorge-mailer/internal/config"
	"github.com/soulteary/gorge-mailer/internal/httpapi"
	"github.com/soulteary/gorge-mailer/internal/mailer"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
)

func main() {
	var cfg *config.Config

	if path := os.Getenv("MAILER_CONFIG_FILE"); path != "" {
		var err error
		cfg, err = config.LoadFromFile(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "failed to load config from %s: %v\n", path, err)
			os.Exit(1)
		}
	} else {
		cfg = config.LoadFromEnv()
	}

	dispatcher, err := mailer.NewDispatcher(cfg.Mailers)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to initialize mailers: %v\n", err)
		os.Exit(1)
	}

	e := echo.New()
	e.Use(middleware.RequestLogger())
	e.Use(middleware.Recover())
	e.Use(middleware.BodyLimit("10M"))

	httpapi.RegisterRoutes(e, &httpapi.Deps{
		Dispatcher: dispatcher,
		Token:      cfg.ServiceToken,
		BodyLimit:  cfg.BodyLimit,
	})

	e.Logger.Fatal(e.Start(cfg.ListenAddr))
}
