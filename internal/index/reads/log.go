package reads

import (
	"context"
	"time"
)

const (
	SurfaceCLI = "cli"
	SurfaceMCP = "mcp"
)

// Entry is one append-only read_log row.
type Entry struct {
	Surface    string
	ClientName string
	Tool       string
	MeetingID  string
	ArtifactID string
	QueryHash  string
}

func Append(ctx context.Context, path string, e Entry) error {
	store, err := open(ctx, path)
	if err != nil {
		return err
	}
	defer store.Close()
	ts := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = store.DB().ExecContext(ctx, `
insert into read_log(ts, surface, client_name, tool, meeting_id, artifact_id, query_hash)
values (?, ?, ?, ?, ?, ?, ?)
`, ts, e.Surface, nullString(e.ClientName), e.Tool, nullString(e.MeetingID), nullString(e.ArtifactID), e.QueryHash)
	return err
}

func nullString(v string) any {
	if v == "" {
		return nil
	}
	return v
}
