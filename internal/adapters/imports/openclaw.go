package imports

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

var openClawDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// readOpenClaw reads previously materialized exports without invoking OpenClaw.
func readOpenClaw(ctx context.Context, root *os.Root) ([]record, error) {
	dates, err := openClawDirectory(root, ".")
	if err != nil {
		return nil, err
	}
	var records []record
	seen := map[string]bool{}
	for _, date := range dates {
		if !openClawDate.MatchString(date.Name()) {
			continue
		}
		sessions, err := openClawDirectory(root, date.Name())
		if err != nil {
			return nil, err
		}
		for _, session := range sessions {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			dir := filepath.Join(date.Name(), session.Name())
			if !session.IsDir() || session.Type()&fs.ModeSymlink != 0 {
				return nil, errors.New("openclaw session is not a directory")
			}
			item, err := readOpenClawSession(root, dir, date.Name())
			if err != nil {
				return nil, err
			}
			if seen[item.id] {
				return nil, errors.New("duplicate openclaw session identity")
			}
			seen[item.id] = true
			records = append(records, item)
		}
	}
	if len(records) == 0 {
		return nil, errors.New("no openclaw sessions found")
	}
	return records, nil
}

func openClawDirectory(root *os.Root, name string) ([]os.DirEntry, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&fs.ModeSymlink != 0 {
		return nil, errors.New("openclaw export path is not a directory")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entries, err := f.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	return entries, nil
}

func readOpenClawSession(root *os.Root, dir, date string) (record, error) {
	var out record
	files := make(map[string][]byte)
	for _, name := range []string{"metadata.json", "transcript.jsonl", "summary.json", "summary.md"} {
		p := filepath.Join(dir, name)
		_, err := root.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) && (name == "summary.json" || name == "summary.md") {
			continue
		}
		if err != nil {
			return out, fmt.Errorf("openclaw export missing required file: %w", err)
		}
		files[name], err = readFile(root, p)
		if err != nil {
			return out, fmt.Errorf("openclaw export file: %w", err)
		}
	}
	if (files["summary.json"] == nil) != (files["summary.md"] == nil) {
		return out, errors.New("incomplete openclaw summary")
	}
	var metadata struct {
		SessionID string `json:"sessionId"`
		StartedAt string `json:"startedAt"`
		Title     string `json:"title"`
		Source    struct {
			ProviderID string `json:"providerId"`
		} `json:"source"`
	}
	if !utf8.Valid(files["metadata.json"]) || json.Unmarshal(files["metadata.json"], &metadata) != nil || strings.TrimSpace(metadata.SessionID) == "" || strings.TrimSpace(metadata.Source.ProviderID) == "" {
		return out, errors.New("unsupported openclaw metadata")
	}
	if _, err := time.Parse(time.RFC3339Nano, metadata.StartedAt); err != nil || !strings.HasPrefix(metadata.StartedAt, date+"T") {
		return out, errors.New("invalid openclaw session date")
	}
	if !utf8.Valid(files["transcript.jsonl"]) {
		return out, errors.New("invalid openclaw transcript encoding")
	}
	var lines []string
	for _, line := range strings.Split(string(files["transcript.jsonl"]), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var utterance struct {
			Text    *string `json:"text"`
			Speaker *struct {
				Label string `json:"label"`
			} `json:"speaker"`
		}
		if json.Unmarshal([]byte(line), &utterance) != nil || utterance.Text == nil {
			return out, errors.New("unsupported openclaw utterance")
		}
		text := strings.TrimSpace(*utterance.Text)
		if text == "" {
			continue
		}
		if utterance.Speaker != nil && utterance.Speaker.Label != "" {
			text = utterance.Speaker.Label + ": " + text
		}
		lines = append(lines, text)
	}
	transcript := len(lines) > 0
	if summary, ok := files["summary.json"]; ok {
		var s struct {
			SessionID      string          `json:"sessionId"`
			Title          *string         `json:"title"`
			GeneratedAt    *string         `json:"generatedAt"`
			Overview       *string         `json:"overview"`
			Transcript     json.RawMessage `json:"transcript"`
			Decisions      json.RawMessage `json:"decisions"`
			ActionItems    json.RawMessage `json:"actionItems"`
			Risks          json.RawMessage `json:"risks"`
			UtteranceCount *int            `json:"utteranceCount"`
		}
		if !utf8.Valid(summary) || json.Unmarshal(summary, &s) != nil || s.SessionID != metadata.SessionID || s.Title == nil || s.GeneratedAt == nil || s.Overview == nil || s.UtteranceCount == nil || *s.UtteranceCount < 0 || !openClawArray(s.Transcript) || !openClawArray(s.Decisions) || !openClawArray(s.ActionItems) || !openClawArray(s.Risks) || !utf8.Valid(files["summary.md"]) {
			return out, errors.New("unsupported openclaw summary")
		}
		if text := strings.TrimSpace(string(files["summary.md"])); text != "" {
			lines = append(lines, text)
		}
	}
	if len(lines) == 0 {
		return out, errors.New("openclaw session has no readable text")
	}
	bundle, err := json.Marshal(struct {
		Format string            `json:"format"`
		Files  map[string][]byte `json:"files"`
	}{"openclaw-meetings-export-v1", files})
	if err != nil {
		return out, err
	}
	identity := sha256.Sum256([]byte(metadata.SessionID + "\x00" + metadata.StartedAt))
	return record{id: fmt.Sprintf("%x", identity), title: metadata.Title, text: strings.Join(lines, "\n"), mime: "application/json", raw: bundle, transcript: transcript}, nil
}

func openClawArray(value json.RawMessage) bool {
	var array []json.RawMessage
	return len(value) > 0 && value[0] == '[' && json.Unmarshal(value, &array) == nil
}
