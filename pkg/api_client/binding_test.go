package api_client

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/developer-overheid-nl/don-api-register/pkg/api_client/models"
	"github.com/developer-overheid-nl/don-register-common/v2/problem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Een oasBody kan een volledig OpenAPI-document zijn: bodies tot
// MaxBodyBytes (10 MiB) worden geaccepteerd, grotere geven 413.
func TestBodyLimit(t *testing.T) {
	body := func(size int) string {
		return `{"organisationUri":"https://example.org","oasBody":"` + strings.Repeat("a", size) + `"}`
	}

	t.Run("POST onder de limiet", func(t *testing.T) {
		var p models.ApiPost
		req := httptest.NewRequest(http.MethodPost, "/v1/apis", strings.NewReader(body(int(MaxBodyBytes)-100)))
		require.NoError(t, bindApiPost(httptest.NewRecorder(), req, &p))
		assert.Len(t, p.OasBody, int(MaxBodyBytes)-100)
	})

	t.Run("POST boven de limiet", func(t *testing.T) {
		var p models.ApiPost
		req := httptest.NewRequest(http.MethodPost, "/v1/apis", strings.NewReader(body(int(MaxBodyBytes))))
		err := bindApiPost(httptest.NewRecorder(), req, &p)
		var pr problem.Problem
		require.ErrorAs(t, err, &pr)
		assert.Equal(t, http.StatusRequestEntityTooLarge, pr.Status)
	})

	t.Run("PUT boven de limiet", func(t *testing.T) {
		var p models.UpdateApiInput
		req := httptest.NewRequest(http.MethodPut, "/v1/apis/x", strings.NewReader(body(int(MaxBodyBytes))))
		err := bindUpdateApiInput(httptest.NewRecorder(), req, &p)
		var pr problem.Problem
		require.ErrorAs(t, err, &pr)
		assert.Equal(t, http.StatusRequestEntityTooLarge, pr.Status)
	})
}
