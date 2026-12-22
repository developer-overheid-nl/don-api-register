package openapi

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestHasRecursiveYAMLAlias(t *testing.T) {
	tests := []struct {
		name        string
		raw         string
		contentType string
		want        bool
	}{
		{
			name:        "zelfverwijzend anker",
			raw:         "components:\n  schemas:\n    Node: &node\n      type: object\n      properties:\n        child: *node\n",
			contentType: "application/yaml",
			want:        true,
		},
		{
			name:        "anker in lijst dat naar zichzelf verwijst",
			raw:         "a: &a\n  - *a\n",
			contentType: "application/x-yaml",
			want:        true,
		},
		{
			name:        "hergebruikt anker zonder cyclus",
			raw:         "base: &base\n  type: string\none: *base\ntwo: *base\n",
			contentType: "application/yaml",
			want:        false,
		},
		{
			name:        "gewone YAML",
			raw:         "openapi: 3.1.0\ninfo:\n  title: T\n",
			contentType: "text/yaml",
			want:        false,
		},
		{
			name:        "geen YAML-contenttype",
			raw:         "a: &a\n  - *a\n",
			contentType: "application/json",
			want:        false,
		},
		{
			name:        "ongeldige YAML",
			raw:         "a: [b\n",
			contentType: "application/yaml",
			want:        false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, hasRecursiveYAMLAlias([]byte(tt.raw), tt.contentType))
		})
	}
}
