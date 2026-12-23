package api_client

import (
	"net/http"
	"strconv"

	apispec "github.com/developer-overheid-nl/don-api-register/api"
	"github.com/developer-overheid-nl/don-api-register/pkg/api_client/handler"
	"github.com/developer-overheid-nl/don-register-common/v2/httpserver"
)

// NewRouter bouwt de HTTP API op de gedeelde httpserver-router (net/http
// met CORS, API-Version, logging, recovery en problem+json voor 404/405).
// Paden, methodes, statuscodes en headers staan in api/openapi.json;
// TestContract bewaakt het gedrag.
func NewRouter(apiVersion string, controller *handler.APIsAPIController) *httpserver.Router {
	rt := httpserver.New(apiVersion, httpserver.Options{
		CORS: httpserver.CORSOptions{
			AllowHeaders:  []string{"Origin", "Content-Length", "Content-Type", "Authorization", "API-Version"},
			ExposeHeaders: []string{"API-Version"},
		},
	})
	onError := httpserver.WithErrorWriter(writeError)

	// APIs
	rt.Handle(http.MethodGet, "/v1/apis",
		httpserver.Endpoint(http.StatusOK, httpserver.FromRequest(bindListApisParams), controller.ListApis, onError))
	rt.Handle(http.MethodGet, "/v1/apis/_search",
		httpserver.Endpoint(http.StatusOK, httpserver.FromRequest(bindListApisSearchParams), controller.SearchApis, onError))
	rt.Handle(http.MethodGet, "/v1/apis/filters",
		httpserver.Endpoint(http.StatusOK, httpserver.FromRequest(bindApiFiltersParams), controller.ListApiFilters, onError))
	rt.Handle(http.MethodGet, "/v1/apis/{id}/feed.rss",
		httpserver.Endpoint(http.StatusOK, httpserver.FromRequest(bindApiParams), noBody(controller.GetApiFeed), onError))

	retrieveJSON := httpserver.Endpoint(http.StatusOK, httpserver.FromRequest(bindApiParams), controller.RetrieveApi, onError)
	retrieveJSONLd := httpserver.Endpoint(http.StatusOK, httpserver.FromRequest(bindApiParams), noBody(controller.RetrieveApiJsonLd), onError)
	rt.HandleFunc(http.MethodGet, "/v1/apis/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Accept")
		if handler.AcceptsJsonLd(r.Header.Get("Accept")) {
			retrieveJSONLd(w, r)
			return
		}
		retrieveJSON(w, r)
	})
	rt.Handle(http.MethodGet, "/v1/apis/{id}/postman",
		httpserver.Endpoint(http.StatusOK, httpserver.FromRequest(bindApiParams), noBody(controller.GetPostman), onError))
	rt.Handle(http.MethodGet, "/v1/apis/{id}/oas/{version}",
		httpserver.Endpoint(http.StatusOK, httpserver.FromRequest(bindApiOasParams), noBody(controller.GetOas), onError))

	// Organisations
	rt.Handle(http.MethodGet, "/v1/organisations",
		httpserver.Endpoint(http.StatusOK, httpserver.NoParams, controller.ListOrganisations, onError))
	rt.Handle(http.MethodPost, "/v1/organisations",
		httpserver.Endpoint(http.StatusCreated, bindOrganisationInput, controller.CreateOrganisation, onError))

	rt.Handle(http.MethodGet, "/v1/lint-results",
		httpserver.Endpoint(http.StatusOK, httpserver.NoParams, controller.ListLintResults, onError))
	rt.Handle(http.MethodPost, "/v1/apis",
		httpserver.Endpoint(http.StatusCreated, bindApiPost, controller.CreateApiFromOas, onError))
	rt.Handle(http.MethodPut, "/v1/apis/{id}",
		httpserver.Endpoint(http.StatusOK, bindUpdateApiInput, controller.UpdateApi, onError))

	// OAS van deze API (api/openapi.json, design-first), ook voor HEAD.
	rt.HandleFunc(http.MethodGet, "/v1/openapi.json", serveOpenAPISpec)
	rt.AllowHead("/v1/openapi.json")

	return rt
}

// noBody maakt een Handler van een handler die zijn response zelf schrijft.
func noBody[P any](fn func(http.ResponseWriter, *http.Request, *P) error) httpserver.Handler[P, struct{}] {
	return func(w http.ResponseWriter, r *http.Request, p *P) (struct{}, error) {
		return struct{}{}, fn(w, r, p)
	}
}

func serveOpenAPISpec(w http.ResponseWriter, _ *http.Request) {
	data := apispec.OpenAPIJSON()
	w.Header().Set("Content-Type", httpserver.ContentTypeJSON)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
