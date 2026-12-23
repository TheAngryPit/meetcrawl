package material

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"
)

const (
	chunkSize = 256 << 10
	MaxSize   = int64(16) << 30
)

const schema = `
create table if not exists file_objects (
  sha256 text primary key not null,
  size integer not null check (size>0)
);
create table if not exists file_chunks (
  sha256 text not null references file_objects,
  ordinal integer not null check (ordinal>=0),
  data blob not null,
  primary key (sha256, ordinal)
) without rowid;
create table if not exists file_captures (
  source_id text not null,
  asset_id text not null,
  source_revision text not null,
  sha256 text not null references file_objects,
  kind text not null,
  content_type text not null,
  name text not null,
  captured_at text not null,
  primary key (source_id, asset_id, source_revision, sha256)
);
create index if not exists file_captures_digest on file_captures(sha256);
create table if not exists file_runs (
  run_id integer primary key,
  started_at text not null,
  detail text not null
);
create table if not exists file_receipts (
 run_id integer not null references file_runs,
 ordinal integer not null,
 identity blob not null,
 metadata blob,
 primary key(run_id,ordinal)
) without rowid;`

type File struct {
	capturedAt                                                   string
	SourceID, AssetID, Revision, Name, ContentType, Kind, SHA256 string
	Size                                                         int64
}

func (f File) valid() bool {
	for _, value := range []string{f.SourceID, f.AssetID, f.Revision, f.ContentType} {
		if strings.TrimSpace(value) == "" || strings.ContainsAny(value, "\r\n\x00") || strings.Contains(value, "://") {
			return false
		}
	}
	return (f.Kind == "attachment" || f.Kind == "recording") && f.Size >= -1 && f.Size <= MaxSize &&
		!strings.ContainsAny(f.Name, "/\\\r\n\x00") && f.Name != "." && f.Name != ".."
}

type Reason string

const (
	Unsupported    Reason = "unsupported"
	Unavailable    Reason = "unavailable"
	Invalid        Reason = "invalid"
	DownloadDenied Reason = "download_denied"
	Missing        Reason = "missing"
	Failed         Reason = "failed"
)

type Report struct {
	Scope           string `json:"scope,omitempty"`
	MetadataTracked bool   `json:"metadata_tracked,omitempty"`
	Tracked         bool   `json:"tracked,omitempty"`
	State           string `json:"state"`
	Listed          int    `json:"listed"`
	Captured        int    `json:"captured"`
	Reused          int    `json:"reused,omitempty"`
	Unchanged       int    `json:"unchanged"`
	Unsupported     int    `json:"unsupported"`
	Unavailable     int    `json:"unavailable"`
	DownloadDenied  int    `json:"download_denied,omitempty"`
	Missing         int    `json:"missing,omitempty"`
	ListingFailed   bool   `json:"listing_failed,omitempty"`
	Invalid         int    `json:"invalid"`
	Failed          int    `json:"failed"`
	Bytes           int64  `json:"bytes"`
}

type Capture struct {
	runID  int64
	ctx    context.Context
	db     *sql.DB
	report Report
}

type scopeKey struct{}

func WithFileScope(ctx context.Context, scope string) context.Context {
	return context.WithValue(ctx, scopeKey{}, scope)
}

func Run(ctx context.Context, db *sql.DB, visit func(*Capture) error) (Report, error) {
	if _, _, err := loadManifest(ctx, db); err != nil {
		return Report{}, err
	}
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return Report{}, err
	}
	hasMetadata, err := hasMetadataColumn(ctx, db)
	if err != nil {
		return Report{}, err
	}
	if !hasMetadata {
		if _, err := db.ExecContext(ctx, "alter table file_receipts add column metadata blob"); err != nil {
			return Report{}, err
		}
	}
	scope, _ := ctx.Value(scopeKey{}).(string)
	initial, err := json.Marshal(Report{Scope: scope, State: "unfinished", Tracked: true, MetadataTracked: true})
	if err != nil {
		return Report{}, err
	}
	res, err := db.ExecContext(ctx, "insert into file_runs(started_at,detail) values(?,?)", time.Now().UTC().Format(time.RFC3339Nano), string(initial))
	if err != nil {
		return Report{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Report{}, err
	}
	c := &Capture{ctx: ctx, db: db, runID: id}
	err = visit(c)
	if err == nil {
		err = ctx.Err()
	}
	r := c.report
	r.Scope = scope
	r.State = "complete"
	if r.Unavailable > 0 {
		r.State = "partial"
	}
	if err != nil || r.Failed+r.Invalid > 0 || r.Captured == 0 {
		r.State = "failed"
		if err == nil {
			err = errors.New("file sync incomplete or no files captured")
		}
	}
	stored := r
	stored.Tracked = true
	stored.MetadataTracked = true
	data, marshalErr := json.Marshal(stored)
	if marshalErr != nil {
		return r, marshalErr
	}
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, recordErr := db.ExecContext(finish, "update file_runs set detail=? where run_id=?", string(data), id)
	return r, errors.Join(err, recordErr)
}

func (c *Capture) ListingFailed() {
	c.report.ListingFailed = true
}

func (c *Capture) Skip(reason Reason) {
	c.report.Listed++
	switch reason {
	case Unsupported:
		c.report.Unsupported++
	case Unavailable:
		c.report.Unavailable++
	case DownloadDenied:
		c.report.Unavailable++
		c.report.DownloadDenied++
	case Missing:
		c.report.Unavailable++
		c.report.Missing++
	case Invalid:
		c.report.Invalid++
	default:
		c.report.Failed++
	}
}

func (c *Capture) Reuse(f File) (bool, error) {
	if f.SHA256 == "" || f.Size <= 0 || !f.valid() {
		return false, nil
	}
	var size int64
	err := c.db.QueryRowContext(c.ctx, `select o.size from file_captures c join file_objects o using (sha256)
where c.source_id=? and c.asset_id=? and c.source_revision=? and c.sha256=? and c.kind=? and c.content_type=? and c.name=?`,
		f.SourceID, f.AssetID, f.Revision, f.SHA256, f.Kind, f.ContentType, f.Name).Scan(&size)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err == nil && size != f.Size {
		err = errCorrupt
	}
	if err == nil {
		err = verifyObject(c.ctx, c.db, f, nil)
	}
	if err == nil {
		err = c.record(c.db, f)
	}
	if err != nil {
		c.Skip(Failed)
		return false, err
	}
	c.report.Listed++
	c.report.Captured++
	c.report.Unchanged++
	c.report.Reused++
	c.report.Bytes += f.Size
	return true, nil
}

func (c *Capture) Add(f File, r io.Reader) error {
	c.report.Listed++
	c.report.Failed++
	if !f.valid() || f.Size == 0 {
		return errors.New("invalid or oversized file metadata")
	}
	tmp, err := os.CreateTemp("", "meetcrawl-file-*")
	if err != nil {
		return err
	}
	defer tmp.Close()
	// An unlinked spool survives only as long as this descriptor, even on a crash.
	if err := os.Remove(tmp.Name()); err != nil {
		return err
	}
	h := sha256.New()
	buf := make([]byte, chunkSize)
	limit := f.Size
	if limit == -1 {
		limit = MaxSize
	}
	n, err := io.CopyBuffer(io.MultiWriter(tmp, h), io.LimitReader(cancelReader{c.ctx, r}, limit+1), buf)
	if err != nil {
		return errors.New("file transfer interrupted")
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if n <= 0 || n > MaxSize || f.Size >= 0 && n != f.Size || f.SHA256 != "" && f.SHA256 != sum {
		return errors.New("file size or digest mismatch")
	}
	if f.ContentType == "application/pdf" {
		valid, err := ValidPDF(tmp, n)
		if err != nil {
			return err
		}
		if !valid {
			c.report.Failed--
			c.report.Invalid++
			return errors.New("invalid PDF attachment")
		}
	}
	f.SHA256, f.Size = sum, n
	repeat, err := c.store(f, tmp, buf)
	if err != nil {
		return err
	}
	c.report.Failed--
	c.report.Captured++
	if repeat {
		c.report.Unchanged++
	}
	c.report.Bytes += n
	return nil
}

type cancelReader struct {
	ctx context.Context
	r   io.Reader
}

func (r cancelReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func (c *Capture) store(f File, tmp *os.File, buf []byte) (bool, error) {
	tx, err := c.db.BeginTx(c.ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(c.ctx, "insert into file_objects(sha256,size) values(?,?) on conflict(sha256) do nothing", f.SHA256, f.Size)
	if err != nil {
		return false, err
	}
	inserted, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if inserted == 0 {
		var size int64
		if err := tx.QueryRowContext(c.ctx, "select size from file_objects where sha256=?", f.SHA256).Scan(&size); err != nil {
			return false, err
		}
		if size != f.Size {
			return false, errCorrupt
		}
		if err := verifyObject(c.ctx, tx, f, nil); err != nil {
			return false, err
		}
	} else {
		for off := int64(0); off < f.Size; off += chunkSize {
			block := buf[:min(int64(len(buf)), f.Size-off)]
			if _, err := tmp.ReadAt(block, off); err != nil {
				return false, err
			}
			if _, err := tx.ExecContext(c.ctx, "insert into file_chunks(sha256,ordinal,data) values(?,?,?)", f.SHA256, off/chunkSize, block); err != nil {
				return false, err
			}
		}
	}
	res, err = tx.ExecContext(c.ctx, `insert into file_captures(source_id,asset_id,source_revision,sha256,kind,content_type,name,captured_at)
values(?,?,?,?,?,?,?,?) on conflict(source_id,asset_id,source_revision,sha256) do nothing`, f.SourceID, f.AssetID, f.Revision, f.SHA256, f.Kind, f.ContentType, f.Name, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return false, err
	}
	inserted, err = res.RowsAffected()
	if err != nil {
		return false, err
	}
	if err := c.record(tx, f); err != nil {
		return false, err
	}
	return inserted == 0, tx.Commit()
}

func ValidPDF(file io.ReaderAt, size int64) (bool, error) {
	if size < 14 {
		return false, nil
	}
	var head [8]byte
	if _, err := file.ReadAt(head[:], 0); err != nil {
		return false, err
	}
	if string(head[:5]) != "%PDF-" || head[5] < '1' || head[5] > '2' || head[6] != '.' || head[7] < '0' || head[7] > '9' {
		return false, nil
	}
	tail := make([]byte, min(size, 1024))
	if _, err := file.ReadAt(tail, size-int64(len(tail))); err != nil {
		return false, err
	}
	return bytes.HasSuffix(bytes.TrimSpace(tail), []byte("%%EOF")), nil
}
