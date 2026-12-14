// Package library stores books, their files and their covers.
package library

// Book is a book as one person sees it.
type Book struct {
	ID          int64   `json:"id"`
	Title       string  `json:"title"`
	Author      string  `json:"author"`
	Series      string  `json:"series"`
	SeriesIndex float64 `json:"seriesIndex"`
	Language    string  `json:"language"`
	Description string  `json:"description"`
	Format      string  `json:"format"` // "epub" or "pdf"
	SizeBytes   int64   `json:"size"`
	Color       string  `json:"color"` // main colour of the cover, as #rrggbb
	HasCover    bool    `json:"hasCover"`
	AddedAt     int64   `json:"addedAt"` // Unix seconds
	IsRead      bool    `json:"read"`
	LastSentAt  int64   `json:"lastSentAt"` // 0 if this person never sent it
}

// Changes are the details people can edit.
type Changes struct {
	Title       string  `json:"title"`
	Author      string  `json:"author"`
	Series      string  `json:"series"`
	SeriesIndex float64 `json:"seriesIndex"`
	Language    string  `json:"language"`
	Description string  `json:"description"`
}

// Changes returns the current editable details, to apply a partial edit to.
func (b Book) Changes() Changes {
	return Changes{
		Title:       b.Title,
		Author:      b.Author,
		Series:      b.Series,
		SeriesIndex: b.SeriesIndex,
		Language:    b.Language,
		Description: b.Description,
	}
}

// Query narrows and orders a list of books. Empty fields don't filter.
type Query struct {
	Search   string
	Sort     string // "added" (default), "title" or "author"
	Author   string
	Language string
	IsRead   *bool // nil shows both
}
