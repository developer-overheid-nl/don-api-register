package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"

	"github.com/developer-overheid-nl/don-api-register/pkg/api_client/handler"
	util "github.com/developer-overheid-nl/don-api-register/pkg/api_client/helpers/util"
	commondatabase "github.com/developer-overheid-nl/don-register-common/v2/database"
	"github.com/developer-overheid-nl/don-register-common/v2/env"
	commonlogging "github.com/developer-overheid-nl/don-register-common/v2/logging"

	api "github.com/developer-overheid-nl/don-api-register/pkg/api_client"
	"github.com/developer-overheid-nl/don-api-register/pkg/api_client/database"
	"github.com/developer-overheid-nl/don-api-register/pkg/api_client/jobs"
	"github.com/developer-overheid-nl/don-api-register/pkg/api_client/repositories"
	"github.com/developer-overheid-nl/don-api-register/pkg/api_client/services"
)

const appName = "api-register"

func newApplicationLogger(output io.Writer, configuredLevel string) (*slog.Logger, error) {
	return commonlogging.NewJSONLogger(output, appName, configuredLevel)
}

func main() {
	// Lokaal ontwikkelen: .env is optioneel; in het cluster komt alle
	// configuratie uit de omgeving en gaan bestaande variabelen voor.
	envErr := env.Load(".env")
	logger, err := newApplicationLogger(os.Stdout, os.Getenv("LOG_LEVEL"))
	if err != nil {
		fallbackLogger, _ := newApplicationLogger(os.Stdout, "info")
		fallbackLogger.Error(
			"invalid logging configuration",
			"component", "application",
			"operation", "configure_logging",
			"error", err,
		)
		os.Exit(1)
	}
	slog.SetDefault(logger)
	commondatabase.ConfigureDefaultLogging(logger)

	if envErr != nil {
		slog.Error(
			"failed to load environment file",
			"component", "application",
			"operation", "load_environment",
			"error", envErr,
		)
		os.Exit(1)
		return
	}

	version, err := util.LoadOASVersion("./api/openapi.json")
	if err != nil {
		slog.Error(
			"failed to load OAS version",
			"component", "application",
			"operation", "load_oas_version",
			"error", err,
		)
		os.Exit(1)
		return
	}
	host := os.Getenv("DB_HOSTNAME")
	user := os.Getenv("DB_USERNAME")
	pass := os.Getenv("DB_PASSWORD")
	dbname := os.Getenv("DB_DBNAME")
	schema := os.Getenv("DB_SCHEMA")

	u := &url.URL{
		Scheme: "postgres",
		Host:   host + ":5432",
		Path:   dbname,
	}
	u.User = url.UserPassword(user, pass)

	q := u.Query()
	// q.Set("sslmode", "require")
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()

	dbcon := u.String()
	db, err := database.Connect(dbcon)
	if err != nil {
		slog.Error(
			"database connection failed",
			"component", "database",
			"operation", "connect",
			"error", err,
		)
		os.Exit(1)
		return
	}
	commondatabase.ConfigureLogging(db, slog.Default())
	apiRepo := repositories.NewApiRepository(db)
	APIsAPIService := services.NewAPIsAPIService(apiRepo)
	APIsAPIController := handler.NewAPIsAPIController(APIsAPIService)
	if err := APIsAPIService.PublishAllApisToTypesense(context.Background()); err != nil {
		slog.Error(
			"initial Typesense synchronization failed",
			"component", "typesense",
			"operation", "bulk_index",
			"error", err,
		)
		os.Exit(1)
		return
	}

	refreshJob := jobs.NewOASRefreshJob(APIsAPIService, context.Background())
	harvesterService := services.NewHarvesterService(APIsAPIService)
	jobs.SchedulePDOKHarvest(context.Background(), harvesterService)
	defer func() {
		if refreshJob != nil {
			refreshJob.Stop()
		}
	}()

	// Start server
	router := api.NewRouter(version, APIsAPIController)

	slog.Info(
		"server started",
		"component", "http_server",
		"operation", "listen",
		"address", ":1337",
	)
	if err := http.ListenAndServe(":1337", router); err != nil {
		slog.Error(
			"HTTP server stopped",
			"component", "http_server",
			"operation", "listen",
			"error", err,
		)
		os.Exit(1)
	}
}
