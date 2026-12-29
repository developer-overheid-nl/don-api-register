package repositories_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/developer-overheid-nl/don-api-register/pkg/api_client/models"
	"github.com/developer-overheid-nl/don-api-register/pkg/api_client/repositories"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func intPtr(v int) *int { return &v }

func setupDB(t *testing.T) *gorm.DB {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&models.Api{},
		&models.Organisation{},
		&models.Server{},
		&models.ApiArtifact{},
		&models.LintResult{},
		&models.LintMessage{},
		&models.LintMessageInfo{},
		&models.ApiFeedEvent{},
	))
	return db
}

func TestApiRepository_SaveAndGet(t *testing.T) {
	db := setupDB(t)
	repo := repositories.NewApiRepository(db)
	orgURI := "org1"
	api := &models.Api{Id: "a1", OasUri: "u1", ContactName: "c", ContactEmail: "e", ContactUrl: "url", Organisation: &models.Organisation{Uri: orgURI, Label: "L"}, OrganisationID: &orgURI}
	err := repo.Save(api)
	require.NoError(t, err)

	got, err := repo.GetApiByID(context.Background(), api.Id)
	require.NoError(t, err)
	assert.Equal(t, "u1", got.OasUri)
}

func TestApiRepository_ListApiFeedEvents(t *testing.T) {
	db := setupDB(t)
	repo := repositories.NewApiRepository(db)
	ctx := context.Background()

	older := models.ApiFeedEvent{
		ID:        "event-older",
		ApiID:     "api-1",
		Type:      models.ApiFeedEventLifecycleChanged,
		Title:     "older",
		CreatedAt: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC),
	}
	newer := models.ApiFeedEvent{
		ID:        "event-newer",
		ApiID:     "api-1",
		Type:      models.ApiFeedEventOASHashChanged,
		Title:     "newer",
		CreatedAt: time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC),
	}
	other := models.ApiFeedEvent{
		ID:        "event-other",
		ApiID:     "api-2",
		Type:      models.ApiFeedEventADRScoreChanged,
		Title:     "other",
		CreatedAt: time.Date(2026, 1, 3, 10, 0, 0, 0, time.UTC),
	}

	require.NoError(t, repo.SaveApiFeedEvent(ctx, &older))
	require.NoError(t, repo.SaveApiFeedEvent(ctx, &newer))
	require.NoError(t, repo.SaveApiFeedEvent(ctx, &other))

	events, err := repo.ListApiFeedEvents(ctx, "api-1", 10)
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.Equal(t, "event-newer", events[0].ID)
	assert.Equal(t, "event-older", events[1].ID)
}

func TestApiRepository_FindByOasUrl(t *testing.T) {
	db := setupDB(t)
	repo := repositories.NewApiRepository(db)
	orgURI := "org1"
	api := &models.Api{Id: "a1", OasUri: "u1", ContactName: "c", ContactEmail: "e", ContactUrl: "url", Organisation: &models.Organisation{Uri: orgURI, Label: "L"}, OrganisationID: &orgURI}
	require.NoError(t, repo.Save(api))

	got, err := repo.FindByOasUrl(context.Background(), "u1")
	require.NoError(t, err)
	assert.NotNil(t, got)
	assert.Equal(t, api.Id, got.Id)
}

func TestApiRepository_GetApisAppliesFilters(t *testing.T) {
	db := setupDB(t)
	repo := repositories.NewApiRepository(db)
	ctx := context.Background()
	orgURI := "org1"
	require.NoError(t, db.Create(&models.Organisation{Uri: orgURI, Label: "Org 1"}).Error)

	apis := []models.Api{
		{
			Id:             "active-api",
			OasUri:         "https://example.com/active.yaml",
			OAS:            models.OASMetadata{Version: "3.1.0"},
			Title:          "Active API",
			Version:        "1.0.0",
			Auth:           "api_key",
			AdrScore:       intPtr(88),
			OrganisationID: &orgURI,
		},
		{
			Id:             "deprecated-api",
			OasUri:         "https://example.com/deprecated.yaml",
			OAS:            models.OASMetadata{Version: "3.0.0"},
			Title:          "Deprecated API",
			Version:        "2.0.0",
			Auth:           "oauth2",
			AdrScore:       nil,
			Deprecated:     time.Now().AddDate(0, 0, -1).Format(time.DateOnly),
			OrganisationID: &orgURI,
		},
	}
	require.NoError(t, db.Create(&apis).Error)

	results, pagination, err := repo.GetApis(ctx, 1, 10, &models.ApiFiltersParams{
		Status:     []string{"deprecated"},
		OasVersion: []string{"3.0.0"},
		Auth:       []string{"oauth2"},
		AdrScore:   []string{"unknown"},
	}, models.ApiSort{Field: models.ApiSortTitle, Order: models.ApiSortAscending})
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.Equal(t, "deprecated-api", results[0].Id)
	assert.Equal(t, 1, pagination.TotalRecords)

	results, pagination, err = repo.GetApis(ctx, 1, 10, &models.ApiFiltersParams{
		Query:      "deprecated",
		Status:     []string{"deprecated"},
		OasVersion: []string{"3.0.0"},
		Auth:       []string{"oauth2"},
	}, models.ApiSort{Field: models.ApiSortTitle, Order: models.ApiSortAscending})
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.Equal(t, "deprecated-api", results[0].Id)
	assert.Equal(t, 1, pagination.TotalRecords)
}

func TestApiRepository_GetApisSearchTreatsLikeWildcardsAsLiterals(t *testing.T) {
	db := setupDB(t)
	repo := repositories.NewApiRepository(db)
	ctx := context.Background()

	apis := []models.Api{
		{
			Id:     "literal-percent-api",
			OasUri: "https://example.com/literal-percent.yaml",
			Title:  "Usage 100% API",
		},
		{
			Id:     "plain-api",
			OasUri: "https://example.com/plain.yaml",
			Title:  "Usage 1000 API",
		},
	}
	require.NoError(t, db.Create(&apis).Error)

	results, pagination, err := repo.GetApis(ctx, 1, 10, &models.ApiFiltersParams{Query: "100%"}, models.ApiSort{Field: models.ApiSortTitle, Order: models.ApiSortAscending})
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.Equal(t, "literal-percent-api", results[0].Id)
	assert.Equal(t, 1, pagination.TotalRecords)
}

func TestApiRepository_GetApisSortsFilteredResultsBeforePagination(t *testing.T) {
	db := setupDB(t)
	repo := repositories.NewApiRepository(db)
	ctx := context.Background()

	apis := []models.Api{
		{Id: "version-1-8", OasUri: "https://example.com/1.8.yaml", Title: "Alpha API", Version: "1.8", Auth: "oauth2"},
		{Id: "version-1-9", OasUri: "https://example.com/1.9.yaml", Title: "Bravo API", Version: "1.9", Auth: "oauth2"},
		{Id: "version-1-10", OasUri: "https://example.com/1.10.yaml", Title: "Zulu API", Version: "1.10", Auth: "oauth2"},
		{Id: "excluded", OasUri: "https://example.com/9.yaml", Title: "Excluded API", Version: "9", Auth: "api_key"},
	}
	require.NoError(t, db.Create(&apis).Error)

	results, pagination, err := repo.GetApis(
		ctx,
		1,
		2,
		&models.ApiFiltersParams{Auth: []string{"oauth2"}},
		models.ApiSort{Field: models.ApiSortVersion, Order: models.ApiSortDescending},
	)

	require.NoError(t, err)
	require.Len(t, results, 2)
	assert.Equal(t, "version-1-10", results[0].Id)
	assert.Equal(t, "version-1-9", results[1].Id)
	assert.Equal(t, 3, pagination.TotalRecords)
	assert.Equal(t, 2, pagination.TotalPages)
}

func TestApiRepository_GetApisDefaultsToTitleAscending(t *testing.T) {
	db := setupDB(t)
	repo := repositories.NewApiRepository(db)
	ctx := context.Background()

	apis := []models.Api{
		{Id: "zulu", OasUri: "https://example.com/zulu.yaml", Title: "Zulu API"},
		{Id: "alpha", OasUri: "https://example.com/alpha.yaml", Title: "alpha API"},
	}
	require.NoError(t, db.Create(&apis).Error)

	results, _, err := repo.GetApis(
		ctx,
		1,
		10,
		&models.ApiFiltersParams{},
		models.ApiSort{Field: models.ApiSortTitle, Order: models.ApiSortAscending},
	)

	require.NoError(t, err)
	require.Len(t, results, 2)
	assert.Equal(t, "alpha", results[0].Id)
	assert.Equal(t, "zulu", results[1].Id)
}

func TestApiRepository_SearchApisFiltersByTitleAndOrganisation(t *testing.T) {
	db := setupDB(t)
	repo := repositories.NewApiRepository(db)
	ctx := context.Background()
	orgA := "org-a"
	orgB := "org-b"
	require.NoError(t, db.Create(&[]models.Organisation{
		{Uri: orgA, Label: "Org A"},
		{Uri: orgB, Label: "Org B"},
	}).Error)
	require.NoError(t, db.Create(&[]models.Api{
		{Id: "match-a", OasUri: "https://example.com/a.yaml", Title: "Realtime API", OrganisationID: &orgA},
		{Id: "match-b", OasUri: "https://example.com/b.yaml", Title: "Realtime API", OrganisationID: &orgB},
		{Id: "other-a", OasUri: "https://example.com/other.yaml", Title: "Batch API", OrganisationID: &orgA},
	}).Error)

	results, pagination, err := repo.SearchApis(ctx, 1, 10, []string{orgA}, "realtime")
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.Equal(t, "match-a", results[0].Id)
	assert.Equal(t, 1, pagination.TotalRecords)
	assert.Equal(t, 1, pagination.TotalPages)

	// Several organisations match any of them.
	results, pagination, err = repo.SearchApis(ctx, 1, 10, []string{orgA, orgB}, "realtime")
	require.NoError(t, err)
	ids := []string{}
	for _, api := range results {
		ids = append(ids, api.Id)
	}
	assert.ElementsMatch(t, []string{"match-a", "match-b"}, ids)
	assert.Equal(t, 2, pagination.TotalRecords)

	list, _, err := repo.GetApis(ctx, 1, 10, &models.ApiFiltersParams{Organisation: []string{orgA, orgB}},
		models.ApiSort{Field: models.ApiSortTitle, Order: models.ApiSortAscending})
	require.NoError(t, err)
	assert.Len(t, list, 3)
}

func TestApiRepository_SearchApisTreatsLikeWildcardsAsLiterals(t *testing.T) {
	db := setupDB(t)
	repo := repositories.NewApiRepository(db)
	ctx := context.Background()

	require.NoError(t, db.Create(&[]models.Api{
		{Id: "literal-percent-api", OasUri: "https://example.com/literal-percent.yaml", Title: "Usage 100% API"},
		{Id: "plain-api", OasUri: "https://example.com/plain.yaml", Title: "Usage 1000 API"},
	}).Error)

	results, pagination, err := repo.SearchApis(ctx, 1, 10, nil, "100%")
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.Equal(t, "literal-percent-api", results[0].Id)
	assert.Equal(t, 1, pagination.TotalRecords)
}

func TestApiRepository_GetApiFilterCountsRespectOtherFilters(t *testing.T) {
	db := setupDB(t)
	repo := repositories.NewApiRepository(db)
	ctx := context.Background()
	orgURI := "org1"
	require.NoError(t, db.Create(&models.Organisation{Uri: orgURI, Label: "Org 1"}).Error)

	apis := []models.Api{
		{
			Id:             "api-key-api",
			OasUri:         "https://example.com/api-key.yaml",
			OAS:            models.OASMetadata{Version: "3.1.0"},
			Title:          "API key API",
			Version:        "1.0.0",
			Auth:           "api_key",
			AdrScore:       intPtr(88),
			OrganisationID: &orgURI,
		},
		{
			Id:             "oauth-api",
			OasUri:         "https://example.com/oauth.yaml",
			OAS:            models.OASMetadata{Version: "3.0.0"},
			Title:          "OAuth API",
			Version:        "2.0.0",
			Auth:           "oauth2",
			AdrScore:       intPtr(42),
			Deprecated:     time.Now().AddDate(0, 0, -1).Format(time.DateOnly),
			OrganisationID: &orgURI,
		},
	}
	require.NoError(t, db.Create(&apis).Error)

	counts, err := repo.GetApiFilterCounts(ctx, &models.ApiFiltersParams{Auth: []string{"oauth2"}})
	require.NoError(t, err)

	statusCounts := map[string]int{}
	for _, fc := range counts.Status {
		statusCounts[fc.Value] = fc.Count
	}
	versionCounts := map[string]int{}
	for _, fc := range counts.OasVersion {
		versionCounts[fc.Value] = fc.Count
	}
	authCounts := map[string]int{}
	for _, fc := range counts.Auth {
		authCounts[fc.Value] = fc.Count
	}

	assert.Equal(t, 1, statusCounts["deprecated"])
	assert.Equal(t, 1, versionCounts["3.0.0"])
	assert.Equal(t, 1, authCounts["api_key"])
	assert.Equal(t, 1, authCounts["oauth2"])

	counts, err = repo.GetApiFilterCounts(ctx, &models.ApiFiltersParams{Query: "OAuth"})
	require.NoError(t, err)
	require.Len(t, counts.Auth, 1)
	assert.Equal(t, "oauth2", counts.Auth[0].Value)
	assert.Equal(t, 1, counts.Auth[0].Count)
}

func TestApiRepository_GetApiFilterCounts_SortsAlphabetically(t *testing.T) {
	db := setupDB(t)
	repo := repositories.NewApiRepository(db)
	ctx := context.Background()
	orgURI := "org1"
	require.NoError(t, db.Create(&models.Organisation{Uri: orgURI, Label: "Org 1"}).Error)

	apis := []models.Api{
		{Id: "api-1", OasUri: "https://example.com/1.yaml", OAS: models.OASMetadata{Version: "3.0.0"}, Title: "API 1", OrganisationID: &orgURI},
		{Id: "api-2", OasUri: "https://example.com/2.yaml", OAS: models.OASMetadata{Version: "3.0.0"}, Title: "API 2", OrganisationID: &orgURI},
		{Id: "api-3", OasUri: "https://example.com/3.yaml", OAS: models.OASMetadata{Version: "3.1.0"}, Title: "API 3", OrganisationID: &orgURI},
		{Id: "api-4", OasUri: "https://example.com/4.yaml", OAS: models.OASMetadata{Version: "3.0.1"}, Title: "API 4", OrganisationID: &orgURI},
	}
	require.NoError(t, db.Create(&apis).Error)

	counts, err := repo.GetApiFilterCounts(ctx, &models.ApiFiltersParams{})
	require.NoError(t, err)
	require.Len(t, counts.OasVersion, 3)

	assert.Equal(t, "3.0.0", counts.OasVersion[0].Value)
	assert.Equal(t, "3.0.1", counts.OasVersion[1].Value)
	assert.Equal(t, "3.1.0", counts.OasVersion[2].Value)
	assert.Equal(t, 2, counts.OasVersion[0].Count)
}

func TestApiRepository_GetApiFilterCounts_SortsOrganisationsAlphabetically(t *testing.T) {
	db := setupDB(t)
	repo := repositories.NewApiRepository(db)
	ctx := context.Background()

	orgA := models.Organisation{Uri: "https://example.com/org-a", Label: "Alpha org"}
	orgB := models.Organisation{Uri: "https://example.com/org-b", Label: "Beta org"}
	orgZ := models.Organisation{Uri: "https://example.com/org-z", Label: "Zeta org"}
	require.NoError(t, db.Create([]models.Organisation{orgZ, orgA, orgB}).Error)

	apis := []models.Api{
		{Id: "api-1", OasUri: "https://example.com/a1.yaml", Title: "API 1", OrganisationID: &orgZ.Uri},
		{Id: "api-2", OasUri: "https://example.com/a2.yaml", Title: "API 2", OrganisationID: &orgZ.Uri},
		{Id: "api-3", OasUri: "https://example.com/a3.yaml", Title: "API 3", OrganisationID: &orgB.Uri},
		{Id: "api-4", OasUri: "https://example.com/a4.yaml", Title: "API 4", OrganisationID: &orgA.Uri},
	}
	require.NoError(t, db.Create(&apis).Error)

	selectedOrganisation := orgB.Uri
	counts, err := repo.GetApiFilterCounts(ctx, &models.ApiFiltersParams{Organisation: []string{selectedOrganisation}})
	require.NoError(t, err)
	require.Len(t, counts.Organisation, 3)

	assert.Equal(t, "Alpha org", counts.Organisation[0].Label)
	assert.Equal(t, orgA.Uri, counts.Organisation[0].Value)
	assert.Equal(t, "Beta org", counts.Organisation[1].Label)
	assert.Equal(t, orgB.Uri, counts.Organisation[1].Value)
	assert.Equal(t, "Zeta org", counts.Organisation[2].Label)
	assert.Equal(t, orgZ.Uri, counts.Organisation[2].Value)
	assert.Equal(t, 2, counts.Organisation[2].Count)
}

func TestApiRepository_SaveLintResult_PersistsMessageRulesetVersion(t *testing.T) {
	db := setupDB(t)
	repo := repositories.NewApiRepository(db)
	ctx := context.Background()

	result := &models.LintResult{
		ID:        "lint-result-1",
		ApiID:     "api-1",
		Successes: true,
		Messages: []models.LintMessage{
			{
				ID:             "lint-message-1",
				Severity:       "warning",
				Code:           "adr-001",
				RulesetVersion: "2026.04",
				CreatedAt:      time.Now(),
			},
		},
		CreatedAt: time.Now(),
	}

	require.NoError(t, repo.SaveLintResult(ctx, result))

	stored, err := repo.GetLintResults(ctx, "api-1")
	require.NoError(t, err)
	require.Len(t, stored, 1)
	require.Len(t, stored[0].Messages, 1)
	assert.Equal(t, "2026.04", stored[0].Messages[0].RulesetVersion)
}

func TestApiRepository_GetLintResultsReturnsOnlyLatestResult(t *testing.T) {
	db := setupDB(t)
	repo := repositories.NewApiRepository(db)
	ctx := context.Background()

	older := &models.LintResult{
		ID:        "lint-result-older",
		ApiID:     "api-1",
		CreatedAt: time.Date(2026, 8, 24, 10, 0, 0, 0, time.UTC),
		Messages: []models.LintMessage{
			{
				ID:   "lint-message-older",
				Code: "old-rule",
				Infos: []models.LintMessageInfo{
					{ID: "lint-info-older", LintMessageID: "lint-message-older", Message: "old-info"},
				},
			},
		},
	}
	newer := &models.LintResult{
		ID:        "lint-result-newer",
		ApiID:     "api-1",
		CreatedAt: time.Date(2026, 8, 25, 10, 0, 0, 0, time.UTC),
		Messages: []models.LintMessage{
			{
				ID:   "lint-message-newer",
				Code: "new-rule",
				Infos: []models.LintMessageInfo{
					{ID: "lint-info-newer", LintMessageID: "lint-message-newer", Message: "new-info"},
				},
			},
		},
	}

	require.NoError(t, repo.SaveLintResult(ctx, older))
	require.NoError(t, repo.SaveLintResult(ctx, newer))

	stored, err := repo.GetLintResults(ctx, "api-1")
	require.NoError(t, err)
	require.Len(t, stored, 1)
	assert.Equal(t, newer.ID, stored[0].ID)
	require.Len(t, stored[0].Messages, 1)
	assert.Equal(t, "new-rule", stored[0].Messages[0].Code)
	require.Len(t, stored[0].Messages[0].Infos, 1)
	assert.Equal(t, "new-info", stored[0].Messages[0].Infos[0].Message)

	history, err := repo.ListLintResults(ctx)
	require.NoError(t, err)
	require.Len(t, history, 2)
	assert.Equal(t, newer.ID, history[0].ID)
	assert.Equal(t, older.ID, history[1].ID)
}

func TestApiRepository_UpdateOASMetadataAndAllApis(t *testing.T) {
	db := setupDB(t)
	repo := repositories.NewApiRepository(db)
	ctx := context.Background()

	api := &models.Api{
		Id:      "api-oas",
		OasUri:  "https://example.org/openapi.json",
		OAS:     models.OASMetadata{Version: "3.0.0", Status: models.OASStatusUnknown, Auth: "api_key"},
		Title:   "OAS API",
		Version: "1.0.0",
	}
	require.NoError(t, repo.Save(api))

	require.NoError(t, repo.UpdateOASMetadata(ctx, api.Id, models.OASMetadata{
		Version: "3.1.0",
		Status:  models.OASStatusValid,
		Auth:    "oauth2",
	}))

	got, err := repo.GetApiByID(ctx, api.Id)
	require.NoError(t, err)
	assert.Equal(t, "3.1.0", got.OAS.Version)
	assert.Equal(t, models.OASStatusValid, got.OAS.Status)
	assert.Equal(t, "oauth2", got.OAS.Auth)

	all, err := repo.AllApis(ctx)
	require.NoError(t, err)
	require.Len(t, all, 1)
	assert.Equal(t, api.Id, all[0].Id)
}

func TestApiRepository_ServerAndArtifactLifecycle(t *testing.T) {
	db := setupDB(t)
	repo := repositories.NewApiRepository(db)
	ctx := context.Background()

	api := &models.Api{Id: "api-artifacts", OasUri: "https://example.org/openapi.json", Title: "Artifacts API"}
	require.NoError(t, repo.Save(api))

	server := models.Server{Id: "server-1", Uri: "https://api.example.org", Description: "Production"}
	require.NoError(t, repo.SaveServer(server))

	original := &models.ApiArtifact{
		ID:          "artifact-original",
		ApiID:       api.Id,
		Kind:        "oas",
		Version:     "3.1",
		Format:      "json",
		Source:      "original",
		Filename:    "oas.json",
		ContentType: "application/json",
		Data:        []byte(`{"openapi":"3.1.0"}`),
		CreatedAt:   time.Now().Add(-time.Hour),
	}
	converted := &models.ApiArtifact{
		ID:          "artifact-converted",
		ApiID:       api.Id,
		Kind:        "oas",
		Version:     "3.1",
		Format:      "yaml",
		Source:      "converted",
		Filename:    "oas.yaml",
		ContentType: "application/yaml",
		Data:        []byte("openapi: 3.1.0"),
		CreatedAt:   time.Now(),
	}
	postman := &models.ApiArtifact{
		ID:          "artifact-postman",
		ApiID:       api.Id,
		Kind:        "postman",
		Filename:    "postman.json",
		ContentType: "application/json",
		Data:        []byte(`{}`),
		CreatedAt:   time.Now(),
	}
	require.NoError(t, repo.SaveArtifact(ctx, original))
	require.NoError(t, repo.SaveArtifact(ctx, converted))
	require.NoError(t, repo.SaveArtifact(ctx, postman))

	has, err := repo.HasArtifactOfKind(ctx, api.Id, "oas")
	require.NoError(t, err)
	assert.True(t, has)

	oas, err := repo.GetOasArtifact(ctx, api.Id, "3.1", "yaml")
	require.NoError(t, err)
	require.NotNil(t, oas)
	assert.Equal(t, "artifact-converted", oas.ID)

	latestPostman, err := repo.GetArtifact(ctx, api.Id, "postman")
	require.NoError(t, err)
	require.NotNil(t, latestPostman)
	assert.Equal(t, "artifact-postman", latestPostman.ID)

	require.NoError(t, repo.DeleteArtifactsByKind(ctx, api.Id, "oas", []string{"artifact-converted"}))

	has, err = repo.HasArtifactOfKind(ctx, api.Id, "oas")
	require.NoError(t, err)
	assert.True(t, has)

	missing, err := repo.GetOasArtifact(ctx, api.Id, "3.1", "json")
	require.NoError(t, err)
	assert.Nil(t, missing)
}

func TestApiRepository_ListLintResultsManyMessages(t *testing.T) {
	db := setupDB(t)
	repo := repositories.NewApiRepository(db)
	ctx := context.Background()

	// Meer messages dan het maximale aantal queryparameters (SQLite 32.766,
	// Postgres 65.535): het preloaden mag niet één IN-lijst met alle ids maken.
	const n = 33000
	require.NoError(t, db.Create(&models.LintResult{ID: "lr-1", ApiID: "api-1", CreatedAt: time.Now()}).Error)
	msgs := make([]models.LintMessage, n)
	for i := range msgs {
		msgs[i] = models.LintMessage{ID: fmt.Sprintf("m-%05d", i), LintResultID: "lr-1", Code: "rule"}
	}
	require.NoError(t, db.CreateInBatches(msgs, 1000).Error)
	require.NoError(t, db.Create(&models.LintMessageInfo{ID: "i-1", LintMessageID: "m-00042", Message: "info"}).Error)

	results, err := repo.ListLintResults(ctx)
	require.NoError(t, err)
	require.Len(t, results, 1)
	require.Len(t, results[0].Messages, n)
	var infos int
	for _, m := range results[0].Messages {
		infos += len(m.Infos)
		if m.ID == "m-00042" {
			require.Len(t, m.Infos, 1)
			assert.Equal(t, "info", m.Infos[0].Message)
		}
	}
	assert.Equal(t, 1, infos)
}
