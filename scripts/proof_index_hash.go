//go:build ignore

package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"

	"github.com/TheAngryPit/meetcrawl/internal/source"
	ckstore "github.com/openclaw/crawlkit/store"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: proof_index_hash <meetcrawl.db>")
		os.Exit(2)
	}
	store, err := ckstore.OpenReadOnly(context.Background(), os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer store.Close()
	dump, err := orderedRowDump(context.Background(), store.DB())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(source.ContentHash(dump))
}

func orderedRowDump(ctx context.Context, db *sql.DB) (string, error) {
	var dump strings.Builder
	for _, table := range []string{"meetings", "meeting_fidelities", "meeting_contents", "content_sources"} {
		colRows, err := db.QueryContext(ctx, "pragma table_info("+table+")")
		if err != nil {
			return "", err
		}
		var cols []string
		for colRows.Next() {
			var cid, notnull, pk int
			var name, ctype string
			var dflt any
			if err := colRows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
				colRows.Close()
				return "", err
			}
			cols = append(cols, name)
		}
		if err := colRows.Close(); err != nil {
			return "", err
		}
		order := strings.Join(cols, ",")
		rows, err := db.QueryContext(ctx, "select "+order+" from "+table+" order by "+order)
		if err != nil {
			return "", err
		}
		for rows.Next() {
			values := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range values {
				ptrs[i] = &values[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				rows.Close()
				return "", err
			}
			dump.WriteString(table + "|")
			for i, v := range values {
				if i > 0 {
					dump.WriteString("\t")
				}
				dump.WriteString(fmt.Sprint(v))
			}
			dump.WriteString("\n")
		}
		if err := rows.Close(); err != nil {
			return "", err
		}
		if err := rows.Err(); err != nil {
			return "", err
		}
	}
	return dump.String(), nil
}
