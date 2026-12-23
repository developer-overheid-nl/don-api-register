package api_client

import (
	"errors"
	"net/http"

	problem "github.com/developer-overheid-nl/don-api-register/pkg/api_client/helpers/problem"
	"github.com/developer-overheid-nl/don-api-register/pkg/api_client/models"
	"github.com/developer-overheid-nl/don-register-common/v2/httpserver"
)

// MaxBodyBytes is de maximale grootte van een JSON request body. Een
// meegestuurde oasBody kan een volledig OpenAPI-document zijn.
const MaxBodyBytes int64 = 10 << 20

// Binders per parametertype. De foutmeldingen zijn gelijk aan die van de
// vorige implementatie (gin + tonic + validator); de gedeelde helpers in
// httpserver zorgen daarvoor. Query parameters worden, net als bij tonic,
// alleen op type gecontroleerd.

func bindListApisParams(r *http.Request, p *models.ListApisParams) error {
	q := httpserver.NewQuery(r, "ListApisParams")
	q.Int("page", "Page", &p.Page)
	q.Int("perPage", "PerPage", &p.PerPage)
	q.Strings("organisation", &p.Organisation)
	q.String("q", "Query", &p.Query)
	q.StringPtr("ids", "Ids", &p.Ids)
	q.Strings("status", &p.Status)
	q.Strings("oasVersion", &p.OasVersion)
	q.Strings("version", &p.Version)
	q.Strings("adrScore", &p.AdrScore)
	q.Strings("auth", &p.Auth)
	q.String("sortBy", "SortBy", &p.SortBy)
	q.String("sortOrder", "SortOrder", &p.SortOrder)
	return q.Err()
}

func bindListApisSearchParams(r *http.Request, p *models.ListApisSearchParams) error {
	q := httpserver.NewQuery(r, "ListApisSearchParams")
	q.Int("page", "Page", &p.Page)
	q.Int("perPage", "PerPage", &p.PerPage)
	q.Strings("organisation", &p.Organisation)
	q.String("q", "Query", &p.Query)
	return q.Err()
}

func bindApiFiltersParams(r *http.Request, p *models.ApiFiltersParams) error {
	q := httpserver.NewQuery(r, "ApiFiltersParams")
	q.Strings("organisation", &p.Organisation)
	q.String("q", "Query", &p.Query)
	q.StringPtr("ids", "Ids", &p.Ids)
	q.Strings("status", &p.Status)
	q.Strings("oasVersion", &p.OasVersion)
	q.Strings("version", &p.Version)
	q.Strings("adrScore", &p.AdrScore)
	q.Strings("auth", &p.Auth)
	return q.Err()
}

func bindApiParams(r *http.Request, p *models.ApiParams) error {
	p.Id = r.PathValue("id")
	return nil
}

func bindApiOasParams(r *http.Request, p *models.ApiOasParams) error {
	p.Id = r.PathValue("id")
	p.Version = r.PathValue("version")
	return nil
}

func bindOrganisationInput(w http.ResponseWriter, r *http.Request, p *models.OrganisationInput) error {
	ok, err := httpserver.DecodeJSONLimit(w, r, p, MaxBodyBytes)
	if err != nil || !ok {
		return err
	}
	return httpserver.ValidationError(httpserver.BodyErrorPrefix, httpserver.Required("OrganisationInput", "Uri", p.Uri))
}

// bindApiPost valideert zoals de vroegere binding-tags:
// oasUrl "required_without=OasBody,omitempty,url", oasBody
// "required_without=OasUrl" en organisationUri "required,url".
func bindApiPost(w http.ResponseWriter, r *http.Request, p *models.ApiPost) error {
	ok, err := httpserver.DecodeJSONLimit(w, r, p, MaxBodyBytes)
	if err != nil || !ok {
		return err
	}
	const typ = "ApiPost"
	var errs []httpserver.FieldError
	if p.OasUrl == "" && p.OasBody == "" {
		errs = append(errs,
			httpserver.FieldError{Namespace: typ + ".OasUrl", Field: "OasUrl", Tag: "required_without", Param: "OasBody"},
			httpserver.FieldError{Namespace: typ + ".OasBody", Field: "OasBody", Tag: "required_without", Param: "OasUrl"},
		)
	} else {
		errs = append(errs, httpserver.OptionalURL(typ, "OasUrl", p.OasUrl)...)
	}
	errs = append(errs, httpserver.RequiredURL(typ, "OrganisationUri", p.OrganisationUri)...)
	return httpserver.ValidationError(httpserver.BodyErrorPrefix, errs)
}

// bindUpdateApiInput valideert zoals de vroegere binding-tags: oasUrl en
// oasBody zijn verplicht als geen van beide en geen lifecycle-datum is
// opgegeven ("required_without_all"), oasUrl is verder "omitempty,url" en
// organisationUri "required,url". Het id komt altijd uit het pad.
func bindUpdateApiInput(w http.ResponseWriter, r *http.Request, p *models.UpdateApiInput) error {
	ok, err := httpserver.DecodeJSONLimit(w, r, p, MaxBodyBytes)
	p.Id = r.PathValue("id")
	if err != nil || !ok {
		return err
	}
	const typ = "UpdateApiInput"
	lifecycle := p.Sunset != (models.OptionalString{}) || p.Deprecated != (models.OptionalString{})
	var errs []httpserver.FieldError
	switch {
	case p.OasUrl == "" && p.OasBody == "" && !lifecycle:
		errs = append(errs,
			httpserver.FieldError{Namespace: typ + ".OasUrl", Field: "OasUrl", Tag: "required_without_all", Param: "OasBody Sunset Deprecated"},
			httpserver.FieldError{Namespace: typ + ".OasBody", Field: "OasBody", Tag: "required_without_all", Param: "OasUrl Sunset Deprecated"},
		)
	default:
		errs = append(errs, httpserver.OptionalURL(typ, "OasUrl", p.OasUrl)...)
	}
	errs = append(errs, httpserver.RequiredURL(typ, "OrganisationUri", p.OrganisationUri)...)
	return httpserver.ValidationError(httpserver.BodyErrorPrefix, errs)
}

// writeError zet fouten om in problem+json, zoals de vroegere tonic error
// hook: een bind- of validatiefout wordt 400 met de melding als enige
// foutregel, een problem gaat ongewijzigd door en al het andere wordt 500
// met de foutmelding als detail.
func writeError(w http.ResponseWriter, _ *http.Request, err error) {
	var be httpserver.BindError
	if errors.As(err, &be) {
		httpserver.WriteProblem(w, problem.NewBadRequest("body", "Invalid input voor update",
			problem.InvalidParam{Name: "body", Reason: be.Error()}))
		return
	}
	if apiErr, ok := err.(problem.APIError); ok { //nolint:errorlint // gewrapte fouten werden ook 500
		httpserver.WriteProblem(w, apiErr)
		return
	}
	httpserver.WriteProblem(w, problem.NewInternalServerError(err.Error()))
}
