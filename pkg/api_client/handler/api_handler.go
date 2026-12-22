package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	problem "github.com/developer-overheid-nl/don-api-register/pkg/api_client/helpers/problem"
	"github.com/developer-overheid-nl/don-api-register/pkg/api_client/helpers/util"
	"github.com/developer-overheid-nl/don-api-register/pkg/api_client/models"
	"github.com/developer-overheid-nl/don-api-register/pkg/api_client/services"
)

// APIsAPIController binds HTTP requests to the APIsAPIService
type APIsAPIController struct {
	Service *services.APIsAPIService
}

// NewAPIsAPIController creates a new controller
func NewAPIsAPIController(s *services.APIsAPIService) *APIsAPIController {
	return &APIsAPIController{Service: s}
}

// ListApis handles GET /apis
func (c *APIsAPIController) ListApis(w http.ResponseWriter, r *http.Request, p *models.ListApisParams) ([]models.ApiSummary, error) {
	if p.Page < 1 {
		p.Page = 1
	}
	if p.PerPage < 1 {
		p.PerPage = 10
	}
	p.BaseURL = routePath(r)
	apis, pagination, err := c.Service.ListApis(r.Context(), p)
	if err != nil {
		return nil, err
	}
	util.SetPaginationHeaders(r, w.Header().Set, pagination)

	return apis, nil
}

// ListApiFilters handles GET /apis/filters
func (c *APIsAPIController) ListApiFilters(_ http.ResponseWriter, r *http.Request, p *models.ApiFiltersParams) ([]models.FilterGroup, error) {
	return c.Service.GetApiFilters(r.Context(), p)
}

// SearchApis handles GET /apis/_search
func (c *APIsAPIController) SearchApis(w http.ResponseWriter, r *http.Request, p *models.ListApisSearchParams) ([]models.ApiSummary, error) {
	if p.Page < 1 {
		p.Page = 1
	}
	if p.PerPage < 1 {
		p.PerPage = 10
	}
	p.BaseURL = routePath(r)
	results, pagination, err := c.Service.SearchApis(r.Context(), p)
	if err != nil {
		return nil, err
	}
	util.SetPaginationHeaders(r, w.Header().Set, pagination)
	return results, nil
}

// RetrieveApi handles GET /apis/:id
func (c *APIsAPIController) RetrieveApi(_ http.ResponseWriter, r *http.Request, params *models.ApiParams) (*models.ApiDetail, error) {
	api, err := c.Service.RetrieveApi(r.Context(), params.Id)
	if err != nil {
		return nil, err
	}
	if api == nil {
		return nil, problem.NewNotFound(params.Id, "Api not found")
	}
	return api, nil
}

// GetApiFeed handles GET /apis/:id/feed.rss
func (c *APIsAPIController) GetApiFeed(w http.ResponseWriter, r *http.Request, params *models.ApiParams) error {
	frontendURL := util.FrontendAPIURL(params.Id)
	data, err := c.Service.GetApiFeed(r.Context(), params.Id, frontendURL)
	if err != nil {
		return err
	}
	if data == nil {
		return problem.NewNotFound(params.Id, "Api not found")
	}
	writeData(w, http.StatusOK, "application/rss+xml; charset=utf-8", data)
	return nil
}

// ListLintResults handles GET /lint-results
func (c *APIsAPIController) ListLintResults(_ http.ResponseWriter, r *http.Request, _ *struct{}) ([]models.LintResult, error) {
	return c.Service.ListLintResults(r.Context())
}

// CreateApiFromOas handles POST /apis
func (c *APIsAPIController) CreateApiFromOas(_ http.ResponseWriter, _ *http.Request, body *models.ApiPost) (*models.ApiSummary, error) {
	created, err := c.Service.CreateApiFromOas(*body)
	if err != nil {
		return nil, err
	}
	return created, nil
}

// UpdateApi handles PUT /apis/:id
func (c *APIsAPIController) UpdateApi(_ http.ResponseWriter, r *http.Request, body *models.UpdateApiInput) (*models.ApiSummary, error) {
	updated, err := c.Service.UpdateOasUri(r.Context(), body)
	if errors.Is(err, services.ErrNeedsPost) {
		return nil, problem.NewNotFound(body.OasUrl, fmt.Sprintf("'%s' moet als nieuwe API geregistreerd worden via POST en de oude API als deprecated worden gemarkeerd", body.OasUrl),
			problem.InvalidParam{Name: "oasUrl", Reason: "Deze URI is nieuw of significant gewijzigd"},
		)
	}
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// ListOrganisations handles GET /organisations
func (c *APIsAPIController) ListOrganisations(w http.ResponseWriter, r *http.Request, _ *struct{}) ([]models.OrganisationSummary, error) {
	orgs, total, err := c.Service.ListOrganisations(r.Context())
	if err != nil {
		return nil, err
	}
	w.Header().Set("Total-Count", strconv.Itoa(total))
	// Convert []models.Organisation to []models.OrganisationSummary
	orgSummaries := make([]models.OrganisationSummary, len(orgs))
	for i, org := range orgs {
		orgSummaries[i] = models.OrganisationSummary{
			Uri:   org.Uri,
			Label: org.Label,
			Links: &models.Links{
				Apis: &models.Link{
					Href: fmt.Sprintf("/v1/apis?organisation=%s", org.Uri),
				},
			},
		}
	}
	return orgSummaries, nil
}

// CreateOrganisation handles POST /organisations
func (c *APIsAPIController) CreateOrganisation(_ http.ResponseWriter, r *http.Request, body *models.OrganisationInput) (*models.Organisation, error) {
	created, err := c.Service.CreateOrganisation(r.Context(), &models.Organisation{
		Uri:   body.Uri,
		Label: body.Label,
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

// GetPostman handles GET /apis/:id/postman
func (c *APIsAPIController) GetPostman(w http.ResponseWriter, r *http.Request, params *models.ApiParams) error {
	art, err := c.Service.GetArtifact(r.Context(), params.Id, "postman")
	if err != nil {
		return err
	}
	if art == nil {
		return problem.NewNotFound(params.Id, "Postman artifact not found")
	}
	if art.ContentType != "" {
		w.Header().Set("Content-Type", art.ContentType)
	}
	if art.Filename != "" {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", art.Filename))
	}
	writeData(w, http.StatusOK, art.ContentType, art.Data)
	return nil
}

func (c *APIsAPIController) GetOas(w http.ResponseWriter, r *http.Request, params *models.ApiOasParams) error {
	version, format, err := parseOASVersionAndFormat(strings.TrimSpace(params.Version))
	if err != nil {
		return problem.NewBadRequest(params.Version, err.Error())
	}
	art, err := c.Service.GetOasDocument(r.Context(), params.Id, version, format)
	if err != nil {
		return err
	}
	if art == nil {
		return problem.NewNotFound(params.Id, "OAS artifact not found")
	}
	if art.ContentType != "" {
		w.Header().Set("Content-Type", art.ContentType)
	}
	if art.Filename != "" {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", art.Filename))
	}
	if art.Version != "" {
		w.Header().Set("OAS-Version", art.Version)
	}
	if art.Source != "" {
		w.Header().Set("OAS-Source", art.Source)
	}
	writeData(w, http.StatusOK, art.ContentType, art.Data)
	return nil
}

func parseOASVersionAndFormat(raw string) (string, string, error) {
	const (
		jsonSuffix = ".json"
		yamlSuffix = ".yaml"
		ymlSuffix  = ".yml"
	)
	if raw == "" {
		return "", "", fmt.Errorf("verwacht pad-formaat {version}.{ext} met json of yaml")
	}
	lower := strings.ToLower(raw)

	switch {
	case strings.HasSuffix(lower, jsonSuffix):
		version := strings.TrimSpace(raw[:len(raw)-len(jsonSuffix)])
		if version == "" {
			return "", "", fmt.Errorf("versie mag niet leeg zijn")
		}
		norm, err := normalizeOASVersion(version)
		if err != nil {
			return "", "", err
		}
		return norm, "json", nil
	case strings.HasSuffix(lower, yamlSuffix):
		version := strings.TrimSpace(raw[:len(raw)-len(yamlSuffix)])
		if version == "" {
			return "", "", fmt.Errorf("versie mag niet leeg zijn")
		}
		norm, err := normalizeOASVersion(version)
		if err != nil {
			return "", "", err
		}
		return norm, "yaml", nil
	case strings.HasSuffix(lower, ymlSuffix):
		version := strings.TrimSpace(raw[:len(raw)-len(ymlSuffix)])
		if version == "" {
			return "", "", fmt.Errorf("versie mag niet leeg zijn")
		}
		norm, err := normalizeOASVersion(version)
		if err != nil {
			return "", "", err
		}
		return norm, "yaml", nil
	default:
		return "", "", fmt.Errorf("verwacht pad-formaat {version}.{ext} met json of yaml")
	}
}

func normalizeOASVersion(version string) (string, error) {
	segments := strings.Split(version, ".")
	if len(segments) < 2 {
		return "", fmt.Errorf("ondersteunde versies zijn 3.0 en 3.1")
	}
	major := strings.TrimSpace(segments[0])
	minor := strings.TrimSpace(segments[1])

	majorInt, err := strconv.Atoi(major)
	if err != nil || majorInt != 3 {
		return "", fmt.Errorf("ondersteunde versies zijn 3.0 en 3.1")
	}
	minorInt, err := strconv.Atoi(minor)
	if err != nil {
		return "", fmt.Errorf("ondersteunde versies zijn 3.0 en 3.1")
	}
	if minorInt != 0 && minorInt != 1 {
		return "", fmt.Errorf("ondersteunde versies zijn 3.0 en 3.1")
	}
	return fmt.Sprintf("3.%d", minorInt), nil
}

// routePath geeft het routepatroon zonder methode, zoals gin's FullPath.
func routePath(r *http.Request) string {
	if _, path, ok := strings.Cut(r.Pattern, " "); ok {
		return path
	}
	return r.Pattern
}

// writeData schrijft data met status, zoals gin's c.Data: een eerder gezet
// Content-Type blijft staan, anders wordt contentType gebruikt.
func writeData(w http.ResponseWriter, status int, contentType string, data []byte) {
	if len(w.Header()["Content-Type"]) == 0 {
		w.Header()["Content-Type"] = []string{contentType}
	}
	w.WriteHeader(status)
	_, _ = w.Write(data)
}
