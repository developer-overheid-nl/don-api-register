package services

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"
)

// Deze tests leggen het huidige gedrag van de YAML<->JSON-conversie vast
// (sigs.k8s.io/yaml, YAML 1.1-semantiek). Een vervanging van de library moet
// precies deze uitvoer blijven geven, anders veranderen opgeslagen artefacten.
func TestToPrettyJSONKeepsYAML11Semantics(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		want string
	}{
		{"yes/on zijn booleans", "a: yes\nb: on\nc: no\n", "{\n  \"a\": true,\n  \"b\": true,\n  \"c\": false\n}"},
		{"datum blijft string", "a: 2001-12-14\n", "{\n  \"a\": \"2001-12-14\"\n}"},
		{"dubbele sleutel: laatste wint", "a: 1\na: 2\n", "{\n  \"a\": 2\n}"},
		{"numerieke sleutels worden strings", "200: ok\n1.5: x\n", "{\n  \"1.5\": \"x\",\n  \"200\": \"ok\"\n}"},
		{"getallen", "a: 0777\nb: 1_000\nc: 1.0\nd: 0x1F\n", "{\n  \"a\": 511,\n  \"b\": 1000,\n  \"c\": 1,\n  \"d\": 31\n}"},
		{"HTML-tekens worden ge-escaped", "a: '<b>&'\n", "{\n  \"a\": \"\\u003cb\\u003e\\u0026\"\n}"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := toPrettyJSON([]byte(tt.yaml), "yaml")
			require.NoError(t, err)
			assert.Equal(t, tt.want, string(got))
		})
	}
}

func TestJSONToYAMLOutputFormat(t *testing.T) {
	in := []byte(`{"openapi":"3.0.3","info":{"title":"x","description":"a very long description that goes on and on and on and on and on and on and on and on and end"},"paths":{"/a":{"get":{"tags":["a","b"],"responses":{"200":{"description":"ok"}}}}}}`)

	got, err := yaml.JSONToYAML(in)
	require.NoError(t, err)

	want := `info:
  description: a very long description that goes on and on and on and on and on and
    on and on and on and end
  title: x
openapi: 3.0.3
paths:
  /a:
    get:
      responses:
        "200":
          description: ok
      tags:
      - a
      - b
`
	assert.Equal(t, want, string(got))
}
