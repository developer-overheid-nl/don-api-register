package models

type ListApisSearchParams struct {
	Page         int
	PerPage      int
	Organisation []string
	Query        string
	BaseURL      string
}
