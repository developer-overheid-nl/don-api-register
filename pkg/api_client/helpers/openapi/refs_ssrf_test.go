package openapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/developer-overheid-nl/don-api-register/pkg/api_client/helpers/safehttp"
)

// Regressietest: externe $refs mogen geen bestanden van de server of interne
// adressen opleveren (gemeld voor don-tools op 22 december 2026).

const refSecret = "GEHEIM-dit-mag-nooit-in-een-resultaat-staan"

func specWithSchemaRef(ref string) []byte {
	return []byte(fmt.Sprintf(`{
  "openapi": "3.0.3",
  "info": {"title": "t", "version": "1.0.0"},
  "paths": {"/a": {"get": {"responses": {"200": {"description": "ok",
    "content": {"application/json": {"schema": {"$ref": %q}}}}}}}}
}`, ref))
}

func assertNoSecret(t *testing.T, res *OASResult, err error) {
	t.Helper()
	if err != nil {
		if strings.Contains(err.Error(), refSecret) {
			t.Fatalf("geheim staat in de foutmelding: %v", err)
		}
		return
	}
	// RenderInline lost alle refs op: zo is te zien of de inhoud is gelezen.
	inline, _ := res.Spec.RenderInline()
	for name, data := range map[string][]byte{"raw": res.Raw, "canonical": res.CanonicalJSON, "inline": inline} {
		if strings.Contains(string(data), refSecret) {
			t.Fatalf("geheim staat in %s", name)
		}
	}
}

func TestParseDoesNotReadFilesViaRef(t *testing.T) {
	dir := t.TempDir()
	secretFile := filepath.Join(dir, "secret.json")
	if err := os.WriteFile(secretFile, []byte(`{"type":"string","example":"`+refSecret+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{secretFile, "file://" + secretFile, "../../../../../../.." + secretFile} {
		res, err := parseValidateAndHash(specWithSchemaRef(ref), "application/json")
		assertNoSecret(t, res, err)
	}
}

func TestParseDoesNotFetchInternalRefs(t *testing.T) {
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"type":"string","example":"` + refSecret + `"}`))
	}))
	defer server.Close()

	safehttp.AllowLoopback = false
	t.Cleanup(func() { safehttp.AllowLoopback = true })

	res, err := parseValidateAndHash(specWithSchemaRef(server.URL+"/schema.json"), "application/json")
	assertNoSecret(t, res, err)
	if hits != 0 {
		t.Fatalf("interne server is %d keer bereikt", hits)
	}
}
