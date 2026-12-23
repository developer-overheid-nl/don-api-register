package api_client_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	api_client "github.com/developer-overheid-nl/don-api-register/pkg/api_client"
	"github.com/developer-overheid-nl/don-api-register/pkg/api_client/handler"
	"github.com/developer-overheid-nl/don-api-register/pkg/api_client/helpers/httpclient"
	"github.com/developer-overheid-nl/don-api-register/pkg/api_client/models"
	"github.com/developer-overheid-nl/don-api-register/pkg/api_client/repositories"
	"github.com/developer-overheid-nl/don-api-register/pkg/api_client/services"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Met -update-contract worden de verwachte responses opnieuw vastgelegd.
var updateContract = flag.Bool("update-contract", false, "leg testdata/contract.golden.json opnieuw vast")

const contractGolden = "testdata/contract.golden.json"

// contractVersion is de API-Version die de router in de contracttests krijgt.
const contractVersion = "1.0.0"

// contractResponse is wat een client van de API ziet: status, alle headers
// en de body, met dynamische waarden (ids, tijden, hosts) genormaliseerd.
type contractResponse struct {
	Status  int                 `json:"status"`
	Headers map[string][]string `json:"headers"`
	Body    string              `json:"body"`
}

type contractCase struct {
	name   string
	method string
	// path mag {oas} bevatten: de basis-URL van de lokale OAS-server.
	path    string
	headers map[string]string
	body    string
	// server bepaalt de opzet: "" (gevulde database), "empty" (lege
	// database), "panic" (handler zonder service) of "dbdown" (gesloten
	// database).
	server string
}

const (
	orgA    = "https://voorbeelden.example.com/organisaties/a"
	orgB    = "https://voorbeelden.example.com/organisaties/b"
	tooiOrg = "https://identifier.overheid.nl/tooi/id/oorg/oorg10103"
)

// contractSpec is een minimale, geldige OAS die de lokale OAS-server
// uitlevert en die ook als oasBody wordt meegestuurd.
const contractSpec = `{
  "openapi": "3.0.3",
  "info": {
    "title": "Nieuwe API",
    "description": "Beschrijving van de nieuwe API",
    "version": "1.0.0",
    "contact": {"name": "Team Nieuw", "email": "nieuw@example.com", "url": "https://example.com/nieuw"}
  },
  "servers": [{"url": "https://api.example.com/nieuw/v1", "description": "Productie"}],
  "externalDocs": {"url": "https://example.com/nieuw/docs"},
  "components": {"securitySchemes": {"key": {"type": "apiKey", "in": "header", "name": "X-Api-Key"}}},
  "security": [{"key": []}],
  "paths": {"/ping": {"get": {"responses": {"200": {"description": "pong"}}}}}
}`

const contractSpecYAML = `openapi: 3.1.0
info:
  title: YAML API
  version: 2.0.0
  contact:
    name: Team YAML
    email: yaml@example.com
    url: https://example.com/yaml
paths:
  /ping:
    get:
      responses:
        "200":
          description: pong
`

const contractSpecZonderContact = `{"openapi":"3.0.3","info":{"title":"Zonder contact","version":"1.0.0"},"paths":{}}`

func contractCases() []contractCase {
	jsonCT := map[string]string{"Content-Type": "application/json"}
	origin := map[string]string{"Origin": "https://developer.overheid.nl"}
	preflight := map[string]string{
		"Origin":                         "https://developer.overheid.nl",
		"Access-Control-Request-Method":  "POST",
		"Access-Control-Request-Headers": "content-type,authorization",
	}
	ldJSON := map[string]string{"Accept": "application/ld+json"}
	specBody, _ := json.Marshal(contractSpec)
	yamlBody, _ := json.Marshal(contractSpecYAML)
	noContactBody, _ := json.Marshal(contractSpecZonderContact)

	return []contractCase{
		// GET /v1/apis
		{name: "apis lijst", method: "GET", path: "/v1/apis"},
		{name: "apis lege database", method: "GET", path: "/v1/apis", server: "empty"},
		{name: "apis paginering", method: "GET", path: "/v1/apis?perPage=1"},
		{name: "apis pagina 2", method: "GET", path: "/v1/apis?page=2&perPage=1"},
		{name: "apis pagina voorbij einde", method: "GET", path: "/v1/apis?page=99&perPage=1"},
		{name: "apis perPage 0 is default", method: "GET", path: "/v1/apis?perPage=0"},
		{name: "apis page 0 is default", method: "GET", path: "/v1/apis?page=0"},
		{name: "apis page negatief", method: "GET", path: "/v1/apis?page=-1"},
		{name: "apis perPage negatief", method: "GET", path: "/v1/apis?perPage=-5"},
		{name: "apis perPage groot", method: "GET", path: "/v1/apis?perPage=1000"},
		{name: "apis lege page", method: "GET", path: "/v1/apis?page="},
		{name: "apis page geen getal", method: "GET", path: "/v1/apis?page=abc"},
		{name: "apis perPage geen getal", method: "GET", path: "/v1/apis?perPage=1.5"},
		{name: "apis page buiten bereik", method: "GET", path: "/v1/apis?page=99999999999999999999"},
		{name: "apis page dubbel", method: "GET", path: "/v1/apis?page=1&page=2"},
		{name: "apis onbekende parameter", method: "GET", path: "/v1/apis?foo=bar"},
		{name: "apis zoekterm", method: "GET", path: "/v1/apis?q=alpha"},
		{name: "apis zoekterm zonder resultaat", method: "GET", path: "/v1/apis?q=bestaat-niet"},
		{name: "apis q dubbel", method: "GET", path: "/v1/apis?q=alpha&q=bravo"},
		{name: "apis organisatie filter", method: "GET", path: "/v1/apis?organisation=" + orgB},
		{name: "apis organisatie herhaald", method: "GET", path: "/v1/apis?organisation=" + orgA + "&organisation=" + orgB},
		{name: "apis organisatie onbekend", method: "GET", path: "/v1/apis?organisation=https://voorbeelden.example.com/organisaties/x"},
		{name: "apis ids filter", method: "GET", path: "/v1/apis?ids=api-alpha,api-charlie"},
		{name: "apis ids leeg", method: "GET", path: "/v1/apis?ids="},
		{name: "apis status deprecated", method: "GET", path: "/v1/apis?status=deprecated"},
		{name: "apis status retired en active", method: "GET", path: "/v1/apis?status=retired&status=active"},
		{name: "apis status onbekend", method: "GET", path: "/v1/apis?status=foo"},
		{name: "apis oasVersion filter", method: "GET", path: "/v1/apis?oasVersion=3.1.0"},
		{name: "apis version filter", method: "GET", path: "/v1/apis?version=2.0.0"},
		{name: "apis version is alias van oasVersion", method: "GET", path: "/v1/apis?version=3.0.3"},
		{name: "apis adrScore filter", method: "GET", path: "/v1/apis?adrScore=90"},
		{name: "apis auth filter", method: "GET", path: "/v1/apis?auth=oauth2"},
		{name: "apis gecombineerde filters", method: "GET", path: "/v1/apis?q=api&organisation=" + orgA + "&status=active&auth=api_key"},
		{name: "apis sortBy title desc", method: "GET", path: "/v1/apis?sortBy=title&sortOrder=desc"},
		{name: "apis sortBy adrScore", method: "GET", path: "/v1/apis?sortBy=adrScore"},
		{name: "apis sortBy version desc", method: "GET", path: "/v1/apis?sortBy=version&sortOrder=desc&perPage=2"},
		{name: "apis sortBy ongeldig", method: "GET", path: "/v1/apis?sortBy=createdAt"},
		{name: "apis sortOrder ongeldig", method: "GET", path: "/v1/apis?sortOrder=sideways"},
		{name: "apis X-Forwarded headers", method: "GET", path: "/v1/apis?perPage=1&page=2", headers: map[string]string{
			"X-Forwarded-Proto": "https", "X-Forwarded-Host": "proxy.example.com", "X-Forwarded-Prefix": "/api-register",
		}},
		{name: "apis publieke host", method: "GET", path: "/v1/apis?perPage=1", headers: map[string]string{"Host": "api.developer.overheid.nl"}},
		{name: "apis met Authorization", method: "GET", path: "/v1/apis?perPage=1", headers: map[string]string{"Authorization": "Bearer ongeldig"}},
		{name: "apis met X-Api-Key", method: "GET", path: "/v1/apis?perPage=1", headers: map[string]string{"X-Api-Key": "ongeldig"}},

		// GET /v1/apis/_search (deprecated)
		{name: "search", method: "GET", path: "/v1/apis/_search?q=alpha"},
		{name: "search paginering", method: "GET", path: "/v1/apis/_search?q=api&perPage=1&page=2"},
		{name: "search zonder q", method: "GET", path: "/v1/apis/_search"},
		{name: "search lege q", method: "GET", path: "/v1/apis/_search?q="},
		{name: "search page geen getal", method: "GET", path: "/v1/apis/_search?q=api&page=x"},
		{name: "search organisatie", method: "GET", path: "/v1/apis/_search?q=api&organisation=" + orgB},

		// GET /v1/apis/filters
		{name: "filters", method: "GET", path: "/v1/apis/filters"},
		{name: "filters lege database", method: "GET", path: "/v1/apis/filters", server: "empty"},
		{name: "filters met selectie", method: "GET", path: "/v1/apis/filters?status=deprecated&auth=oauth2&organisation=" + orgB},
		{name: "filters met zoekterm", method: "GET", path: "/v1/apis/filters?q=alpha"},
		{name: "filters met ids", method: "GET", path: "/v1/apis/filters?ids=api-alpha"},
		{name: "filters negeert page", method: "GET", path: "/v1/apis/filters?page=abc"},

		// GET /v1/apis/{id}
		{name: "api", method: "GET", path: "/v1/apis/api-alpha"},
		{name: "api deprecated", method: "GET", path: "/v1/apis/api-bravo"},
		{name: "api retired", method: "GET", path: "/v1/apis/api-charlie"},
		{name: "api onbekend", method: "GET", path: "/v1/apis/bestaat-niet"},
		{name: "api id met spatie", method: "GET", path: "/v1/apis/a%20b"},
		{name: "api json-ld", method: "GET", path: "/v1/apis/api-alpha", headers: ldJSON},
		{name: "api json-ld met parameters", method: "GET", path: "/v1/apis/api-alpha", headers: map[string]string{"Accept": "text/html, application/ld+json;q=0.9"}},
		{name: "api json-ld onbekend", method: "GET", path: "/v1/apis/bestaat-niet", headers: ldJSON},
		{name: "api accept xml", method: "GET", path: "/v1/apis/api-alpha", headers: map[string]string{"Accept": "application/xml"}},

		// GET /v1/apis/{id}/feed.rss
		{name: "feed", method: "GET", path: "/v1/apis/api-alpha/feed.rss"},
		{name: "feed zonder events", method: "GET", path: "/v1/apis/api-bravo/feed.rss"},
		{name: "feed onbekend", method: "GET", path: "/v1/apis/bestaat-niet/feed.rss"},

		// GET /v1/apis/{id}/postman
		{name: "postman", method: "GET", path: "/v1/apis/api-alpha/postman"},
		{name: "postman ontbreekt", method: "GET", path: "/v1/apis/api-bravo/postman"},
		{name: "postman onbekende api", method: "GET", path: "/v1/apis/bestaat-niet/postman"},

		// GET /v1/apis/{id}/oas/{version}
		{name: "oas 3.1 json", method: "GET", path: "/v1/apis/api-alpha/oas/3.1.json"},
		{name: "oas 3.0 yaml", method: "GET", path: "/v1/apis/api-alpha/oas/3.0.yaml"},
		{name: "oas 3.0 yml", method: "GET", path: "/v1/apis/api-alpha/oas/3.0.yml"},
		{name: "oas 3.1 yaml niet opgeslagen", method: "GET", path: "/v1/apis/api-alpha/oas/3.1.yaml"},
		{name: "oas 3.0 json niet opgeslagen", method: "GET", path: "/v1/apis/api-alpha/oas/3.0.json"},
		{name: "oas hoofdletters", method: "GET", path: "/v1/apis/api-alpha/oas/3.1.JSON"},
		{name: "oas patchversie", method: "GET", path: "/v1/apis/api-alpha/oas/3.1.0.json"},
		{name: "oas versie 3.2", method: "GET", path: "/v1/apis/api-alpha/oas/3.2.json"},
		{name: "oas versie 2.0", method: "GET", path: "/v1/apis/api-alpha/oas/2.0.json"},
		{name: "oas alleen major", method: "GET", path: "/v1/apis/api-alpha/oas/3.json"},
		{name: "oas lege versie", method: "GET", path: "/v1/apis/api-alpha/oas/.json"},
		{name: "oas onbekende extensie", method: "GET", path: "/v1/apis/api-alpha/oas/3.1.xml"},
		{name: "oas zonder extensie", method: "GET", path: "/v1/apis/api-alpha/oas/3.1"},
		{name: "oas onbekende api", method: "GET", path: "/v1/apis/bestaat-niet/oas/3.1.json"},
		{name: "oas zonder versie", method: "GET", path: "/v1/apis/api-alpha/oas"},

		// GET /v1/lint-results
		{name: "lint-results", method: "GET", path: "/v1/lint-results"},
		{name: "lint-results lege database", method: "GET", path: "/v1/lint-results", server: "empty"},
		{name: "lint-results met query", method: "GET", path: "/v1/lint-results?page=abc"},

		// /v1/organisations
		{name: "organisaties", method: "GET", path: "/v1/organisations"},
		{name: "organisaties lege database", method: "GET", path: "/v1/organisations", server: "empty"},
		{name: "organisaties met query", method: "GET", path: "/v1/organisations?page=abc"},
		{name: "organisatie aanmaken", method: "POST", path: "/v1/organisations", headers: jsonCT,
			body: `{"uri":"https://voorbeelden.example.com/organisaties/nieuw","label":"Nieuwe organisatie"}`},
		{name: "organisatie aanmaken via TOOI", method: "POST", path: "/v1/organisations", headers: jsonCT, body: `{"uri":"` + tooiOrg + `"}`},
		{name: "organisatie TOOI-label wint", method: "POST", path: "/v1/organisations", headers: jsonCT, body: `{"uri":"` + tooiOrg + `","label":"Eigen label"}`},
		{name: "organisatie TOOI onbekend met label", method: "POST", path: "/v1/organisations", headers: jsonCT,
			body: `{"uri":"https://identifier.overheid.nl/tooi/id/gemeente/gm9999","label":"Terugval"}`},
		{name: "organisatie TOOI onbekend zonder label", method: "POST", path: "/v1/organisations", headers: jsonCT,
			body: `{"uri":"https://identifier.overheid.nl/tooi/id/gemeente/gm9999"}`},
		{name: "organisatie zonder label", method: "POST", path: "/v1/organisations", headers: jsonCT,
			body: `{"uri":"https://voorbeelden.example.com/organisaties/nieuw"}`},
		{name: "organisatie dubbel", method: "POST", path: "/v1/organisations", headers: jsonCT, body: `{"uri":"` + orgA + `","label":"Dubbel"}`},
		{name: "organisatie geen url", method: "POST", path: "/v1/organisations", headers: jsonCT, body: `{"uri":"geen-url","label":"x"}`},
		{name: "organisatie leeg object", method: "POST", path: "/v1/organisations", headers: jsonCT, body: `{}`},
		{name: "organisatie lege body", method: "POST", path: "/v1/organisations", headers: jsonCT},
		{name: "organisatie ongeldige json", method: "POST", path: "/v1/organisations", headers: jsonCT, body: `{"uri":`},
		{name: "organisatie verkeerd json-type", method: "POST", path: "/v1/organisations", headers: jsonCT, body: `{"uri":5}`},
		{name: "organisatie json array", method: "POST", path: "/v1/organisations", headers: jsonCT, body: `[]`},
		{name: "organisatie zonder content-type", method: "POST", path: "/v1/organisations",
			body: `{"uri":"https://voorbeelden.example.com/organisaties/nieuw","label":"Nieuwe organisatie"}`},
		{name: "organisatie onbekende velden", method: "POST", path: "/v1/organisations", headers: jsonCT,
			body: `{"uri":"https://voorbeelden.example.com/organisaties/nieuw","label":"Nieuwe organisatie","foo":1}`},

		// POST /v1/apis
		{name: "api registreren met oasBody", method: "POST", path: "/v1/apis", headers: jsonCT,
			body: `{"oasBody":` + string(specBody) + `,"organisationUri":"` + orgA + `"}`},
		{name: "api registreren met yaml oasBody", method: "POST", path: "/v1/apis", headers: jsonCT,
			body: `{"oasBody":` + string(yamlBody) + `,"organisationUri":"` + orgB + `"}`},
		{name: "api registreren met oasUrl", method: "POST", path: "/v1/apis", headers: jsonCT,
			body: `{"oasUrl":"{oas}/spec.json","organisationUri":"` + orgA + `"}`},
		{name: "api registreren nieuwe TOOI-organisatie", method: "POST", path: "/v1/apis", headers: jsonCT,
			body: `{"oasUrl":"{oas}/spec.json","organisationUri":"` + tooiOrg + `"}`},
		{name: "api registreren onbekende organisatie", method: "POST", path: "/v1/apis", headers: jsonCT,
			body: `{"oasUrl":"{oas}/spec.json","organisationUri":"https://voorbeelden.example.com/organisaties/x"}`},
		{name: "api registreren contact uit body", method: "POST", path: "/v1/apis", headers: jsonCT,
			body: `{"oasBody":` + string(noContactBody) + `,"organisationUri":"` + orgA + `","contact":{"name":"Body","email":"body@example.com","url":"https://example.com/body"}}`},
		{name: "api registreren zonder contact", method: "POST", path: "/v1/apis", headers: jsonCT,
			body: `{"oasBody":` + string(noContactBody) + `,"organisationUri":"` + orgA + `"}`},
		{name: "api registreren dubbel", method: "POST", path: "/v1/apis", headers: jsonCT,
			body: `{"oasUrl":"https://voorbeelden.example.com/apis/alpha/openapi.json","oasBody":` + string(specBody) + `,"organisationUri":"` + orgA + `"}`},
		{name: "api registreren oasUrl 404", method: "POST", path: "/v1/apis", headers: jsonCT,
			body: `{"oasUrl":"{oas}/weg.json","organisationUri":"` + orgA + `"}`},
		{name: "api registreren oasUrl geen OAS", method: "POST", path: "/v1/apis", headers: jsonCT,
			body: `{"oasUrl":"{oas}/kapot.json","organisationUri":"` + orgA + `"}`},
		{name: "api registreren oasBody geen OAS", method: "POST", path: "/v1/apis", headers: jsonCT,
			body: `{"oasBody":"dit is geen openapi","organisationUri":"` + orgA + `"}`},
		{name: "api registreren oasUrl geen url", method: "POST", path: "/v1/apis", headers: jsonCT,
			body: `{"oasUrl":"geen-url","organisationUri":"` + orgA + `"}`},
		{name: "api registreren organisationUri geen url", method: "POST", path: "/v1/apis", headers: jsonCT,
			body: `{"oasBody":` + string(specBody) + `,"organisationUri":"geen-url"}`},
		{name: "api registreren zonder oas", method: "POST", path: "/v1/apis", headers: jsonCT, body: `{"organisationUri":"` + orgA + `"}`},
		{name: "api registreren zonder organisatie", method: "POST", path: "/v1/apis", headers: jsonCT, body: `{"oasBody":` + string(specBody) + `}`},
		{name: "api registreren leeg object", method: "POST", path: "/v1/apis", headers: jsonCT, body: `{}`},
		{name: "api registreren lege body", method: "POST", path: "/v1/apis", headers: jsonCT},
		{name: "api registreren ongeldige json", method: "POST", path: "/v1/apis", headers: jsonCT, body: `{"oasUrl":`},
		{name: "api registreren verkeerd json-type", method: "POST", path: "/v1/apis", headers: jsonCT, body: `{"oasUrl":5}`},
		{name: "api registreren zonder content-type", method: "POST", path: "/v1/apis",
			body: `{"oasBody":` + string(specBody) + `,"organisationUri":"` + orgA + `"}`},
		{name: "api registreren grote body", method: "POST", path: "/v1/apis", headers: jsonCT,
			body: `{"oasBody":` + string(specBody) + `,"organisationUri":"` + orgA + `","x":"` + strings.Repeat("a", 2<<20) + `"}`},
		{name: "api registreren met eigen id", method: "POST", path: "/v1/apis", headers: jsonCT,
			body: `{"id":"eigen-id","oasBody":` + string(specBody) + `,"organisationUri":"` + orgA + `"}`},

		// PUT /v1/apis/{id}
		{name: "api bijwerken lifecycle", method: "PUT", path: "/v1/apis/api-alpha", headers: jsonCT,
			body: `{"organisationUri":"` + orgA + `","sunset":"2099-02-02","deprecated":"2098-02-02"}`},
		{name: "api bijwerken sunset wissen", method: "PUT", path: "/v1/apis/api-bravo", headers: jsonCT,
			body: `{"organisationUri":"` + orgB + `","sunset":null}`},
		{name: "api bijwerken ongeldige datum", method: "PUT", path: "/v1/apis/api-alpha", headers: jsonCT,
			body: `{"organisationUri":"` + orgA + `","sunset":"morgen"}`},
		{name: "api bijwerken met oasBody", method: "PUT", path: "/v1/apis/api-alpha", headers: jsonCT,
			body: `{"oasBody":` + string(specBody) + `,"organisationUri":"` + orgA + `"}`},
		{name: "api bijwerken met oasUrl", method: "PUT", path: "/v1/apis/api-alpha", headers: jsonCT,
			body: `{"oasUrl":"{oas}/spec.json","organisationUri":"` + orgA + `"}`},
		{name: "api bijwerken oas verdwenen", method: "PUT", path: "/v1/apis/api-weg", headers: jsonCT,
			body: `{"oasUrl":"{oas}/weg.json","organisationUri":"` + orgA + `"}`},
		{name: "api bijwerken oasUrl geen OAS", method: "PUT", path: "/v1/apis/api-alpha", headers: jsonCT,
			body: `{"oasUrl":"{oas}/kapot.json","organisationUri":"` + orgA + `"}`},
		{name: "api bijwerken andere organisatie", method: "PUT", path: "/v1/apis/api-alpha", headers: jsonCT,
			body: `{"organisationUri":"` + orgB + `","sunset":"2099-02-02"}`},
		{name: "api bijwerken onbekend met oas", method: "PUT", path: "/v1/apis/bestaat-niet", headers: jsonCT,
			body: `{"oasUrl":"{oas}/spec.json","organisationUri":"` + orgA + `"}`},
		{name: "api bijwerken onbekend zonder oas", method: "PUT", path: "/v1/apis/bestaat-niet", headers: jsonCT,
			body: `{"organisationUri":"` + orgA + `","sunset":"2099-02-02"}`},
		{name: "api bijwerken zonder wijziging", method: "PUT", path: "/v1/apis/api-alpha", headers: jsonCT,
			body: `{"organisationUri":"` + orgA + `"}`},
		{name: "api bijwerken zonder organisatie", method: "PUT", path: "/v1/apis/api-alpha", headers: jsonCT, body: `{"sunset":"2099-02-02"}`},
		{name: "api bijwerken leeg object", method: "PUT", path: "/v1/apis/api-alpha", headers: jsonCT, body: `{}`},
		{name: "api bijwerken lege body", method: "PUT", path: "/v1/apis/api-alpha", headers: jsonCT},
		{name: "api bijwerken ongeldige json", method: "PUT", path: "/v1/apis/api-alpha", headers: jsonCT, body: `{"sunset":`},
		{name: "api bijwerken id in body genegeerd", method: "PUT", path: "/v1/apis/api-alpha", headers: jsonCT,
			body: `{"id":"api-bravo","organisationUri":"` + orgA + `","sunset":"2099-02-02"}`},

		// OAS van de API zelf
		{name: "openapi.json", method: "GET", path: "/v1/openapi.json"},
		{name: "openapi.json HEAD", method: "HEAD", path: "/v1/openapi.json"},
		{name: "openapi.json POST", method: "POST", path: "/v1/openapi.json"},
		{name: "openapi.json slash", method: "GET", path: "/v1/openapi.json/"},

		// Routering: 404, 405 en trailing slashes
		{name: "onbekend pad", method: "GET", path: "/v1/bestaat-niet"},
		{name: "root", method: "GET", path: "/"},
		{name: "v1", method: "GET", path: "/v1"},
		{name: "health", method: "GET", path: "/health"},
		{name: "v1 health", method: "GET", path: "/v1/health"},
		{name: "hoofdletters", method: "GET", path: "/V1/apis"},
		{name: "dubbele slash", method: "GET", path: "/v1//apis"},
		{name: "apis slash", method: "GET", path: "/v1/apis/"},
		{name: "apis slash met query", method: "GET", path: "/v1/apis/?q=alpha"},
		{name: "api slash", method: "GET", path: "/v1/apis/api-alpha/"},
		{name: "filters slash", method: "GET", path: "/v1/apis/filters/"},
		{name: "organisaties slash", method: "GET", path: "/v1/organisations/"},
		{name: "POST apis slash", method: "POST", path: "/v1/apis/", headers: jsonCT, body: `{}`},
		{name: "DELETE api", method: "DELETE", path: "/v1/apis/api-alpha"},
		{name: "PATCH api", method: "PATCH", path: "/v1/apis/api-alpha"},
		{name: "DELETE apis", method: "DELETE", path: "/v1/apis"},
		{name: "PUT organisaties", method: "PUT", path: "/v1/organisations"},
		{name: "POST lint-results", method: "POST", path: "/v1/lint-results"},
		{name: "POST filters", method: "POST", path: "/v1/apis/filters"},
		{name: "PUT filters", method: "PUT", path: "/v1/apis/filters", headers: jsonCT, body: `{"organisationUri":"` + orgA + `","sunset":"2099-02-02"}`},
		{name: "PUT _search", method: "PUT", path: "/v1/apis/_search", headers: jsonCT, body: `{"organisationUri":"` + orgA + `","sunset":"2099-02-02"}`},
		{name: "POST feed", method: "POST", path: "/v1/apis/api-alpha/feed.rss"},
		{name: "HEAD apis", method: "HEAD", path: "/v1/apis"},
		{name: "PATCH onbekend pad", method: "PATCH", path: "/v1/bestaat-niet"},

		// CORS
		{name: "cors GET", method: "GET", path: "/v1/apis?perPage=1", headers: origin},
		{name: "cors 404", method: "GET", path: "/v1/bestaat-niet", headers: origin},
		{name: "cors 405", method: "DELETE", path: "/v1/apis", headers: origin},
		{name: "cors 400", method: "GET", path: "/v1/apis?page=abc", headers: origin},
		{name: "cors POST", method: "POST", path: "/v1/organisations", headers: map[string]string{"Origin": "https://developer.overheid.nl", "Content-Type": "application/json"},
			body: `{"uri":"https://voorbeelden.example.com/organisaties/nieuw","label":"Nieuwe organisatie"}`},
		{name: "cors openapi.json", method: "GET", path: "/v1/openapi.json", headers: origin},
		{name: "cors preflight apis", method: "OPTIONS", path: "/v1/apis", headers: preflight},
		{name: "cors preflight api", method: "OPTIONS", path: "/v1/apis/api-alpha", headers: map[string]string{
			"Origin": "https://developer.overheid.nl", "Access-Control-Request-Method": "PUT", "Access-Control-Request-Headers": "content-type",
		}},
		{name: "cors preflight onbekende header", method: "OPTIONS", path: "/v1/apis", headers: map[string]string{
			"Origin": "https://developer.overheid.nl", "Access-Control-Request-Method": "GET", "Access-Control-Request-Headers": "x-api-key",
		}},
		{name: "cors preflight onbekend pad", method: "OPTIONS", path: "/v1/bestaat-niet", headers: preflight},
		{name: "cors preflight alleen origin", method: "OPTIONS", path: "/v1/apis", headers: origin},
		{name: "OPTIONS zonder origin", method: "OPTIONS", path: "/v1/apis"},
		{name: "OPTIONS zonder origin onbekend pad", method: "OPTIONS", path: "/v1/bestaat-niet"},

		// Fouten in de server
		{name: "panic", method: "GET", path: "/v1/apis", server: "panic"},
		{name: "panic met origin", method: "GET", path: "/v1/apis/api-alpha", headers: origin, server: "panic"},
		{name: "panic feed", method: "GET", path: "/v1/apis/api-alpha/feed.rss", server: "panic"},
		{name: "database weg", method: "GET", path: "/v1/apis", server: "dbdown"},
		{name: "database weg api", method: "GET", path: "/v1/apis/api-alpha", server: "dbdown"},
		{name: "database weg filters", method: "GET", path: "/v1/apis/filters", server: "dbdown"},
		{name: "database weg organisaties", method: "GET", path: "/v1/organisations", server: "dbdown"},
		{name: "database weg POST organisatie", method: "POST", path: "/v1/organisations", headers: jsonCT,
			body: `{"uri":"https://voorbeelden.example.com/organisaties/nieuw","label":"Nieuwe organisatie"}`, server: "dbdown"},
		{name: "database weg POST api", method: "POST", path: "/v1/apis", headers: jsonCT,
			body: `{"oasBody":` + string(specBody) + `,"organisationUri":"` + orgA + `"}`, server: "dbdown"},
		{name: "database weg openapi.json", method: "GET", path: "/v1/openapi.json", server: "dbdown"},
	}
}

// TestContract legt per route het zichtbare gedrag van de API vast: status,
// headers en body, ook voor foutgevallen, CORS en routering. De verwachte
// responses staan in testdata/contract.golden.json.
func TestContract(t *testing.T) {
	// Geen achtergrondwerk naar buiten: tools en Typesense staan uit.
	t.Setenv("TOOLS_API_ENDPOINT", "")
	t.Setenv("TYPESENSE_ENDPOINT", "")
	t.Setenv("TYPESENSE_BASE_URL", "")

	// TOOI wordt lokaal nagebootst; ander uitgaand verkeer via deze client
	// faalt direct.
	prevClient := httpclient.HTTPClient
	httpclient.HTTPClient = &http.Client{Transport: roundTripFunc(fakeTOOI)}
	t.Cleanup(func() { httpclient.HTTPClient = prevClient })

	oasSrv := httptest.NewServer(http.HandlerFunc(serveContractOAS))
	t.Cleanup(oasSrv.Close)

	want := map[string]contractResponse{}
	if !*updateContract {
		raw, err := os.ReadFile(contractGolden)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(raw, &want))
	}

	got := map[string]contractResponse{}
	for _, tc := range contractCases() {
		t.Run(tc.name, func(t *testing.T) {
			resp := runContractCase(t, tc, oasSrv.URL)
			got[tc.name] = resp
			if *updateContract {
				return
			}
			exp, ok := want[tc.name]
			require.True(t, ok, "geen vastgelegde response voor %q", tc.name)
			assert.Equal(t, exp, resp)
		})
	}

	if *updateContract {
		raw, err := json.MarshalIndent(got, "", "  ")
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(contractGolden, append(raw, '\n'), 0o600))
		return
	}
	assert.Len(t, got, len(want), "vastgelegde cases die niet meer bestaan")
}

func runContractCase(t *testing.T, tc contractCase, oasURL string) contractResponse {
	t.Helper()
	srv := httptest.NewServer(contractServer(t, tc.server, oasURL))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	oasHost := strings.TrimPrefix(oasURL, "http://")

	path := strings.ReplaceAll(tc.path, "{oas}", oasURL)
	var body io.Reader
	if tc.body != "" {
		body = strings.NewReader(strings.ReplaceAll(tc.body, "{oas}", oasURL))
	}
	req, err := http.NewRequestWithContext(context.Background(), tc.method, srv.URL+path, body)
	require.NoError(t, err)
	for k, v := range tc.headers {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	require.NoError(t, err)

	// Een nieuw geregistreerde API krijgt een willekeurig shortid.
	createdID := ""
	if tc.method == http.MethodPost && res.StatusCode == http.StatusCreated && strings.HasPrefix(path, "/v1/apis") {
		var created struct {
			ID string `json:"id"`
		}
		require.NoError(t, json.Unmarshal(raw, &created))
		createdID = created.ID
	}
	now := time.Now()
	today := now.Format(time.DateOnly)
	// Een verdwenen OAS zet sunset en deprecated op gisteren.
	yesterday := now.AddDate(0, 0, -1).Format(time.DateOnly)

	normalize := func(s string) string {
		if createdID != "" {
			s = strings.ReplaceAll(s, createdID, "<createdID>")
		}
		s = strings.ReplaceAll(s, oasHost, "<oas-host>")
		s = strings.ReplaceAll(s, host, "<host>")
		s = uuidRe.ReplaceAllString(s, "<uuid>")
		s = timeRe.ReplaceAllString(s, "<time>")
		s = strings.ReplaceAll(s, yesterday, "<yesterday>")
		return strings.ReplaceAll(s, today, "<today>")
	}

	headers := map[string][]string{}
	for k, vs := range res.Header {
		switch k {
		case "Date", "Last-Modified":
			vs = []string{"<time>"}
		case "Content-Length":
			// Varieert met genormaliseerde waarden; de body zelf wordt wel
			// exact vergeleken.
			vs = []string{"<length>"}
		}
		out := make([]string, len(vs))
		for i, v := range vs {
			out[i] = normalize(v)
		}
		sort.Strings(out)
		headers[k] = out
	}

	b := normalize(string(raw))
	if strings.HasPrefix(path, "/v1/openapi.json") && res.StatusCode == http.StatusOK && len(raw) > 0 {
		// De geserveerde OAS staat in api/openapi.json; hier telt alleen
		// dat precies die bytes worden uitgeleverd.
		sum := sha256.Sum256(raw)
		b = "sha256:" + hex.EncodeToString(sum[:])
	}
	return contractResponse{Status: res.StatusCode, Headers: headers, Body: b}
}

var (
	uuidRe = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	timeRe = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d)`)
)

// contractServer bouwt de API zoals cmd/main.go dat doet, met een
// deterministisch gevulde sqlite-database.
func contractServer(t *testing.T, kind, oasURL string) http.Handler {
	t.Helper()
	if kind == "panic" {
		// Zonder service raakt elke handler een nil pointer.
		return api_client.NewRouter(contractVersion, handler.NewAPIsAPIController(nil))
	}

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(
		&models.Organisation{},
		&models.Server{},
		&models.Api{},
		&models.LintResult{},
		&models.LintMessage{},
		&models.LintMessageInfo{},
		&models.ApiArtifact{},
		&models.ApiFeedEvent{},
	))

	repo := repositories.NewApiRepository(db)
	if kind == "" {
		seedContractData(t, repo, oasURL)
	}
	if kind == "dbdown" {
		require.NoError(t, sqlDB.Close())
	}
	return api_client.NewRouter(contractVersion, handler.NewAPIsAPIController(services.NewAPIsAPIService(repo)))
}

func seedContractData(t *testing.T, repo repositories.ApiRepository, oasURL string) {
	t.Helper()
	ctx := context.Background()
	a, b := orgA, orgB
	require.NoError(t, repo.SaveOrganisatie(&models.Organisation{Uri: orgA, Label: "Organisatie A"}))
	require.NoError(t, repo.SaveOrganisatie(&models.Organisation{Uri: orgB, Label: "Organisatie B"}))

	score90, score60 := 90, 60
	apis := []*models.Api{
		{
			Id: "api-alpha", OasUri: "https://voorbeelden.example.com/apis/alpha/openapi.json", OasHash: "hash-alpha",
			OAS:     models.OASMetadata{Version: "3.1.0", Status: models.OASStatusValid, Auth: "api_key"},
			DocsUrl: "https://voorbeelden.example.com/apis/alpha/docs", Title: "Alpha API",
			Description: "Eerste **API** met een [link](https://example.com) <&>", Auth: "api_key", AdrScore: &score90,
			RepositoryUri: "https://github.com/org/alpha",
			ContactName:   "Team Alpha", ContactUrl: "https://example.com/alpha", ContactEmail: "alpha@example.com",
			OrganisationID: &a, Version: "1.10.0",
			Servers: []models.Server{{Id: "srv-alpha", Uri: "https://api.example.com/alpha/v1", Description: "Productie"}},
		},
		{
			Id: "api-bravo", OasUri: "https://voorbeelden.example.com/apis/bravo/openapi.yaml", OasHash: "hash-bravo",
			OAS:   models.OASMetadata{Version: "3.0.3", Status: models.OASStatusValid, Auth: "oauth2"},
			Title: "Bravo API", Description: "Verouderde API", Auth: "oauth2", AdrScore: &score60,
			ContactName: "Team Bravo", ContactEmail: "bravo@example.com",
			OrganisationID: &b, Version: "2.0.0", Deprecated: "2020-01-01", Sunset: "2099-12-31",
		},
		{
			Id: "api-charlie", OasUri: "https://voorbeelden.example.com/apis/charlie/openapi.json", OasHash: "hash-charlie",
			OAS:   models.OASMetadata{Version: "3.0.0", Status: models.OASStatusUnreachable},
			Title: "Charlie API", ContactName: "Team Charlie", ContactUrl: "https://example.com/charlie",
			OrganisationID: &a, Version: "1.9.0", Deprecated: "2020-01-01", Sunset: "2020-06-01",
		},
		{
			Id: "api-weg", OasUri: oasURL + "/weg.json", OasHash: "hash-weg",
			OAS:   models.OASMetadata{Version: "3.0.3", Status: models.OASStatusValid},
			Title: "Verdwenen API", ContactName: "Team Weg", ContactEmail: "weg@example.com",
			OrganisationID: &a, Version: "1.0.0",
		},
	}
	for _, api := range apis {
		require.NoError(t, repo.Save(api))
	}

	created := time.Date(2026, 5, 6, 12, 0, 0, 0, time.UTC)
	require.NoError(t, repo.SaveLintResult(ctx, &models.LintResult{
		ID: "lint-alpha", ApiID: "api-alpha", Successes: false, Failures: 1, Warnings: 1, CreatedAt: created,
		Messages: []models.LintMessage{{
			ID: "lint-msg-1", Line: 12, Column: 4, Severity: "error", Code: "nlgov:missing-version-header",
			RulesetVersion: "2026.04", CreatedAt: created,
			Infos: []models.LintMessageInfo{{ID: "lint-info-1", Message: "Return the full version number", Path: "$.paths./ping.get.responses.200"}},
		}},
	}))

	for _, art := range []*models.ApiArtifact{
		{ID: "art-postman", ApiID: "api-alpha", Kind: "postman", Filename: "alpha-api.postman_collection.json",
			ContentType: "application/json", Data: []byte(`{"info":{"name":"Alpha API"}}`), CreatedAt: created},
		{ID: "art-oas-31-json", ApiID: "api-alpha", Kind: "oas", Version: "3.1", Format: "json", Source: "original",
			Filename: "oas-3.1-original.json", ContentType: "application/json", Data: []byte(`{"openapi":"3.1.0"}`), CreatedAt: created},
		{ID: "art-oas-30-yaml", ApiID: "api-alpha", Kind: "oas", Version: "3.0", Format: "yaml", Source: "converted",
			Filename: "oas-3.0-converted.yaml", ContentType: "application/yaml", Data: []byte("openapi: 3.0.3\n"), CreatedAt: created},
	} {
		require.NoError(t, repo.SaveArtifact(ctx, art))
	}

	for i, ev := range []models.ApiFeedEvent{
		{ID: "feed-1", ApiID: "api-alpha", Type: models.ApiFeedEventOASHashChanged, Title: "OpenAPI-specificatie gewijzigd",
			Description: "De inhoud van de OpenAPI-specificatie is gewijzigd.", OldValue: "oud", NewValue: "nieuw"},
		{ID: "feed-2", ApiID: "api-alpha", Type: models.ApiFeedEventADRScoreChanged, Title: "ADR-score gewijzigd",
			Description: "De ADR-score is gewijzigd van 80 naar 90.", OldValue: "80", NewValue: "90"},
	} {
		ev.CreatedAt = created.Add(time.Duration(i) * time.Hour)
		require.NoError(t, repo.SaveApiFeedEvent(ctx, &ev))
	}
}

// serveContractOAS speelt een externe server die OAS-documenten uitlevert.
func serveContractOAS(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/spec.json":
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, contractSpec)
	case "/kapot.json":
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, "dit is geen openapi")
	default:
		http.NotFound(w, r)
	}
}

// fakeTOOI beantwoordt TOOI-verzoeken; al het andere verkeer faalt.
func fakeTOOI(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	switch req.URL.String() {
	case tooiOrg:
		rec.Header().Set("Content-Type", "application/ld+json")
		_, _ = io.WriteString(rec, `[{"@graph":[{"@id":"`+tooiOrg+`","http://www.w3.org/2000/01/rdf-schema#label":[{"@value":"Geonovum","@language":"nl"}]}]}]`)
	default:
		rec.WriteHeader(http.StatusNotFound)
	}
	return rec.Result(), nil
}
