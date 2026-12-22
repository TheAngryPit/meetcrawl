package api

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/TheAngryPit/meetcrawl/internal/gmeet/detect"
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
)

const folderType = "application/vnd.google-apps.folder"

func (c *LiveClient) collectDocsUnderRoots(ctx context.Context, roots []string) (map[string]DriveDoc, error) {
	out := map[string]DriveDoc{}
	err := c.walk(ctx, roots, "modifiedTime", func(f *drive.File, path string) {
		if f.MimeType != "application/vnd.google-apps.document" || !detect.IsGeminiDocTitle(f.Name) {
			return
		}
		mod, _ := parseTime(f.ModifiedTime)
		out[f.Id] = DriveDoc{ID: f.Id, Name: f.Name, MimeType: f.MimeType, ModifiedTime: mod, RevisionID: fmt.Sprint(f.Version), ParentPath: path}
	})
	return out, err
}

func (c *LiveClient) list(ctx context.Context, q, fields string, visit func(*drive.File) error) error {
	seen := map[string]bool{}
	token := ""
	for {
		call := c.drive.Files.List().Q(q).Fields(googleapi.Field("nextPageToken,incompleteSearch,files(" + fields + ")")).PageSize(100).Context(ctx)
		if token != "" {
			call.PageToken(token)
		}
		page, err := call.Do()
		if err != nil {
			return errors.New("drive: listing failed")
		}
		if page.IncompleteSearch {
			return errors.New("drive: returned an incomplete search")
		}
		for _, f := range page.Files {
			if f == nil || f.Id == "" || strings.ContainsAny(f.Id, "/\\'?#") || f.Id == "." || f.Id == ".." {
				return errors.New("invalid Drive file identity")
			}
			if err := visit(f); err != nil {
				return err
			}
		}
		token = page.NextPageToken
		if token == "" {
			return nil
		}
		if seen[token] || strings.TrimSpace(token) == "" {
			return errors.New("invalid Drive page continuation")
		}
		seen[token] = true
	}
}

func (c *LiveClient) findFolderByPath(ctx context.Context, path string) (string, error) {
	parent := "root"
	for _, segment := range strings.Split(strings.Trim(path, "/"), "/") {
		segment = strings.TrimSpace(segment)
		if segment == "" {
			return "", errors.New("empty Drive folder path component")
		}
		q := fmt.Sprintf("mimeType='%s' and trashed=false and name='%s' and '%s' in parents", folderType, escapeDriveQuery(segment), parent)
		id := ""
		err := c.list(ctx, q, "id", func(f *drive.File) error {
			if id != "" && id != f.Id {
				return errors.New("ambiguous Drive folder path, configure a folder ID")
			}
			id = f.Id
			return nil
		})
		if err != nil {
			return "", err
		}
		if id == "" {
			return "", errors.New("drive: folder not found")
		}
		parent = id
	}
	return parent, nil
}

func escapeDriveQuery(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	return strings.ReplaceAll(s, "'", `\'`)
}

func (c *LiveClient) walk(ctx context.Context, roots []string, extra string, visit func(*drive.File, string)) error {
	if len(roots) == 0 {
		roots = []string{"Google Meet"}
	}
	type folder struct{ id, path string }
	var queue []folder
	var firstErr error
	for _, root := range roots {
		id := strings.TrimSpace(root)
		if id == "" {
			continue
		}
		if !detect.LooksLikeFolderID(id) {
			var err error
			id, err = c.findFolderByPath(ctx, id)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
		}
		queue = append(queue, folder{id: id})
	}
	if len(queue) == 0 && firstErr == nil {
		return errors.New("no Drive folder roots configured")
	}
	visited := map[string]bool{}
	versions := map[string]int64{}
	for len(queue) > 0 {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		parent := queue[0]
		queue = queue[1:]
		if visited[parent.id] {
			continue
		}
		visited[parent.id] = true
		q := fmt.Sprintf("'%s' in parents and trashed=false", parent.id)
		err := c.list(ctx, q, "id,name,mimeType,version,"+extra, func(f *drive.File) error {
			if f.MimeType == folderType {
				path := f.Name
				if parent.path != "" {
					path = parent.path + "/" + path
				}
				queue = append(queue, folder{f.Id, path})
				return nil
			}
			if v, ok := versions[f.Id]; ok {
				if v != f.Version {
					return errors.New("drive: file changed during listing")
				}
				return nil
			}
			versions[f.Id] = f.Version
			visit(f, parent.path)
			return nil
		})
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
