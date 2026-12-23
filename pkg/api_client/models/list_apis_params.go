package models

import "strings"

type ListApisParams struct {
	Page         int
	PerPage      int
	Organisation []string
	Query        string
	Ids          *string
	Status       []string
	OasVersion   []string
	Version      []string
	AdrScore     []string
	Auth         []string
	SortBy       string
	SortOrder    string
	BaseURL      string
}

// FilterIDs returns the sanitized ID list from the `ids` query parameter.
func (p *ListApisParams) FilterIDs() *string {
	if p == nil {
		return nil
	}
	return trimPointer(p.Ids)
}

func (p *ListApisParams) ApiFilters() *ApiFiltersParams {
	if p == nil {
		return &ApiFiltersParams{}
	}
	return &ApiFiltersParams{
		Organisation: append([]string(nil), p.Organisation...),
		Query:        p.Query,
		Ids:          p.FilterIDs(),
		Status:       append([]string(nil), p.Status...),
		OasVersion:   append([]string(nil), p.OasVersion...),
		Version:      append([]string(nil), p.Version...),
		AdrScore:     append([]string(nil), p.AdrScore...),
		Auth:         append([]string(nil), p.Auth...),
	}
}

func trimPointer(val *string) *string {
	if val == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*val)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}
