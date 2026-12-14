package library

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/Patrick-Vogt/bookery/server/internal/apperror"
)

// bookColumns matches scanBook. It takes the current user's id twice.
const bookColumns = `b.id, b.title, b.author, b.series, b.series_index, b.language, b.description,
	b.format, b.size, b.color, b.has_cover, b.added_at,
	EXISTS (SELECT 1 FROM reads r WHERE r.book_id = b.id AND r.user_id = ?),
	coalesce((SELECT max(sent_at) FROM sends s WHERE s.book_id = b.id AND s.user_id = ? AND s.error = ''), 0)`

const newestFirst = "b.added_at DESC, b.id DESC"

var sortOrders = map[string]string{
	"":       newestFirst,
	"added":  newestFirst,
	"title":  "b.title COLLATE NOCASE, b.id",
	"author": "b.author COLLATE NOCASE, b.series, b.series_index, b.title COLLATE NOCASE",
}

func scanBook(row interface{ Scan(...any) error }) (Book, error) {
	var book Book
	err := row.Scan(
		&book.ID, &book.Title, &book.Author, &book.Series, &book.SeriesIndex, &book.Language, &book.Description,
		&book.Format, &book.SizeBytes, &book.Color, &book.HasCover, &book.AddedAt,
		&book.IsRead, &book.LastSentAt)
	return book, err
}

// List returns the books that match query, as the given person sees them.
func (l *Library) List(ctx context.Context, userID int64, query Query) ([]Book, error) {
	order, isKnownSort := sortOrders[query.Sort]
	if !isKnownSort {
		return nil, apperror.Invalid("Sort by added, title or author.")
	}
	where, args := query.conditions(userID)

	// Only fixed strings are joined into the statement; every value is a parameter.
	statement := "SELECT " + bookColumns + " FROM books b WHERE " + where + " ORDER BY " + order
	rows, err := l.db.QueryContext(ctx, statement, append([]any{userID, userID}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("list books: %w", err)
	}
	defer rows.Close()

	books := []Book{}
	for rows.Next() {
		book, err := scanBook(rows)
		if err != nil {
			return nil, fmt.Errorf("read book: %w", err)
		}
		books = append(books, book)
	}
	return books, rows.Err()
}

// conditions builds the WHERE clause and its parameters.
func (q Query) conditions(userID int64) (string, []any) {
	conditions := []string{"1"}
	args := []any{}

	if match := fullTextQuery(q.Search); match != "" {
		conditions = append(conditions, "b.id IN (SELECT rowid FROM books_fts WHERE books_fts MATCH ?)")
		args = append(args, match)
	} else if strings.TrimSpace(q.Search) != "" {
		conditions = append(conditions, "0") // only punctuation: nothing matches
	}
	if q.Author != "" {
		conditions = append(conditions, "b.author = ?")
		args = append(args, q.Author)
	}
	if q.Language != "" {
		conditions = append(conditions, "b.language = ?")
		args = append(args, q.Language)
	}
	if q.IsRead != nil {
		condition := "EXISTS (SELECT 1 FROM reads r WHERE r.book_id = b.id AND r.user_id = ?)"
		if !*q.IsRead {
			condition = "NOT " + condition
		}
		conditions = append(conditions, condition)
		args = append(args, userID)
	}
	return strings.Join(conditions, " AND "), args
}

// fullTextQuery turns what someone typed into a safe FTS5 prefix query.
func fullTextQuery(search string) string {
	words := strings.FieldsFunc(search, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
	for i, word := range words {
		words[i] = `"` + word + `"*`
	}
	return strings.Join(words, " ")
}
