package localfiles

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TheAngryPit/meetcrawl/internal/material"
)

type Paths struct{ DBPath, CacheDir, LogDir string }
type Store interface {
	Close() error
	CaptureFiles(context.Context, func(*material.Capture) error) (material.Report, error)
}

func Scan(ctx context.Context, dir string, cfg Paths, open func() (Store, error)) (material.Report, error) {
	return scan(ctx, dir, cfg, open, false)
}

// ScanKrisp captures files in the selected directory and its meeting folders.
func ScanKrisp(ctx context.Context, dir string, cfg Paths, open func() (Store, error)) (material.Report, error) {
	return scan(ctx, dir, cfg, open, true)
}

type listedFile struct {
	dir      *listedDir
	entry    fs.DirEntry
	identity string
	text     bool
}

type listedDir struct {
	name string
	info os.FileInfo
}

func scan(ctx context.Context, dir string, cfg Paths, open func() (Store, error), krisp bool) (material.Report, error) {
	if strings.TrimSpace(dir) == "" {
		return material.Report{}, errors.New("file sync requires an explicit source directory without a fixture")
	}
	sourceDir, err := filepath.Abs(dir)
	if err != nil {
		return material.Report{}, errors.New("cannot resolve file source directory")
	}
	info, err := os.Lstat(sourceDir)
	if err != nil || !info.IsDir() {
		return material.Report{}, errors.New("file source must be an accessible directory, with no directory symlink")
	}
	root, err := os.OpenRoot(sourceDir)
	if err != nil {
		return material.Report{}, errors.New("cannot open file source directory")
	}
	defer root.Close()
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		return material.Report{}, errors.New("file source directory changed while opening")
	}
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return material.Report{}, errors.New("cannot list file source directory")
	}
	files := make([]listedFile, 0, len(entries))
	var dirs []listedDir
	var allInfos []os.FileInfo
	for _, entry := range entries {
		name := entry.Name()
		entryInfo, err := entry.Info()
		if err != nil {
			return material.Report{}, errors.New("cannot inspect source entry")
		}
		allInfos = append(allInfos, entryInfo)
		if !krisp || !entry.IsDir() || strings.HasPrefix(name, ".") || strings.ContainsAny(name, "\\\r\n") {
			files = append(files, listedFile{nil, entry, name, krisp})
			continue
		}
		before, err := root.Lstat(name)
		if err != nil || !before.IsDir() {
			return material.Report{}, errors.New("cannot inspect meeting directory")
		}
		child, err := root.OpenRoot(name)
		if err != nil {
			return material.Report{}, errors.New("cannot open meeting directory")
		}
		childInfo, err := child.Stat(".")
		if err != nil || !sameDirectory(before, childInfo) {
			child.Close()
			return material.Report{}, errors.New("meeting directory changed while opening")
		}
		d := listedDir{name, before}
		dirs = append(dirs, d)
		children, err := fs.ReadDir(child.FS(), ".")
		if err != nil {
			child.Close()
			return material.Report{}, errors.New("cannot list meeting directory")
		}
		for _, item := range children {
			itemInfo, err := item.Info()
			if err != nil {
				child.Close()
				return material.Report{}, errors.New("cannot inspect meeting file")
			}
			allInfos = append(allInfos, itemInfo)
			files = append(files, listedFile{&d, item, filepath.Join(name, item.Name()), true})
		}
		if err := child.Close(); err != nil {
			return material.Report{}, errors.New("cannot close meeting directory")
		}
	}
	if err := checkFileArchive(cfg, sourceDir, opened, allInfos); err != nil {
		return material.Report{}, err
	}
	current, err := os.Lstat(sourceDir)
	if err != nil || !os.SameFile(opened, current) {
		return material.Report{}, errors.New("file source directory changed while opening")
	}
	if err := ctx.Err(); err != nil {
		return material.Report{}, err
	}
	store, err := open()
	if err != nil {
		return material.Report{}, err
	}
	defer store.Close()
	return store.CaptureFiles(ctx, func(sink *material.Capture) error {
		for _, file := range files {
			if err := ctx.Err(); err != nil {
				return err
			}
			sourceRoot := root
			if file.dir != nil {
				current, err := root.Lstat(file.dir.name)
				if err != nil || !current.IsDir() || !sameDirectory(file.dir.info, current) {
					sink.ListingFailed()
					return errors.New("meeting directory changed during capture")
				}
				child, err := root.OpenRoot(file.dir.name)
				if err != nil {
					sink.ListingFailed()
					return errors.New("cannot reopen meeting directory")
				}
				childInfo, err := child.Stat(".")
				if err != nil || !sameDirectory(file.dir.info, childInfo) {
					child.Close()
					sink.ListingFailed()
					return errors.New("meeting directory changed while reopening")
				}
				sourceRoot = child
			}
			err := captureLocalFile(sourceRoot, file.entry, file.identity, file.text, sink)
			if file.dir != nil {
				err = errors.Join(err, sourceRoot.Close())
			}
			if err != nil {
				return err
			}
		}
		for _, d := range dirs {
			current, err := root.Lstat(d.name)
			if err != nil || !current.IsDir() || !sameDirectory(d.info, current) {
				sink.ListingFailed()
				return errors.New("meeting directory changed during capture")
			}
		}
		if krisp {
			current, err := os.Lstat(sourceDir)
			if err != nil || !sameDirectory(opened, current) {
				sink.ListingFailed()
				return errors.New("file source directory changed during capture")
			}
		}
		return nil
	})
}

func sameDirectory(before, after os.FileInfo) bool {
	return after.IsDir() && before.Mode() == after.Mode() && os.SameFile(before, after) && before.ModTime().Equal(after.ModTime())
}

func checkFileArchive(cfg Paths, sourceDir string, sourceInfo os.FileInfo, entries []os.FileInfo) error {
	if strings.TrimSpace(cfg.DBPath) == "" || cfg.DBPath == ":memory:" || strings.HasPrefix(cfg.DBPath, "file:") {
		return errors.New("file sync requires an archive filesystem path")
	}
	sourceDir, err := filepath.EvalSymlinks(sourceDir)
	if err != nil {
		return errors.New("cannot resolve file source directory")
	}
	archiveDir, err := os.Stat(filepath.Dir(cfg.DBPath))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("cannot inspect file archive directory")
	}
	if archiveDir != nil {
		if inside, err := directoryContains(archiveDir, sourceDir); err != nil || inside {
			return errors.New("file source directory overlaps the archive")
		}
	}
	for _, path := range []string{cfg.DBPath, cfg.DBPath + "-wal", cfg.DBPath + "-shm", cfg.DBPath + "-journal", cfg.CacheDir, cfg.LogDir} {
		if path == "" || path == "." {
			continue
		}
		path, err := filepath.Abs(path)
		if err != nil {
			return errors.New("cannot resolve file archive path")
		}
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			for _, entry := range entries {
				if os.SameFile(info, entry) {
					return errors.New("file source contains an archive file")
				}
			}
			path, err = filepath.EvalSymlinks(path)
			if err != nil {
				return errors.New("cannot resolve file archive path")
			}
		}
		if inside, err := directoryContains(sourceInfo, path); err != nil || inside {
			return errors.New("file source directory overlaps the archive")
		}
	}
	return nil
}

func directoryContains(dir os.FileInfo, path string) (bool, error) {
	for {
		real, err := filepath.EvalSymlinks(path)
		if err == nil {
			for path := real; ; path = filepath.Dir(path) {
				info, err := os.Stat(path)
				if err != nil {
					return false, err
				}
				if os.SameFile(info, dir) {
					return true, nil
				}
				if filepath.Dir(path) == path {
					return false, nil
				}
			}
		}
		if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return false, errors.New("cannot resolve path")
		}
		path = filepath.Dir(path)
	}
}

func captureLocalFile(root *os.Root, entry fs.DirEntry, identity string, allowText bool, sink *material.Capture) error {
	name := entry.Name()
	ext := strings.ToLower(filepath.Ext(name))
	format, ok := localFormats[ext]
	if allowText && (ext == ".md" || ext == ".txt") {
		format = localFormat{"attachment", "text/plain"}
		ok = true
	}
	if !ok || !entry.Type().IsRegular() || strings.HasPrefix(name, ".") || strings.ContainsAny(name, "\\\r\n") {
		sink.Skip(material.Unsupported)
		return nil
	}
	info, err := root.Lstat(name)
	if err != nil {
		sink.Skip(material.Unavailable)
		return nil
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 != 0 {
		sink.Skip(material.Unsupported)
		return nil
	}
	if info.Size() <= 0 || info.Size() > material.MaxSize {
		sink.Skip(material.Invalid)
		return nil
	}
	file, err := openLocalFile(root, name)
	if err != nil {
		sink.Skip(material.Unavailable)
		return nil
	}
	defer file.Close()
	reader := &localFileReader{file: file, root: root, name: name, info: info}
	if !reader.unchanged() {
		sink.Skip(material.Invalid)
		return nil
	}
	var prefix [512]byte
	n, err := file.ReadAt(prefix[:min(int64(len(prefix)), info.Size())], 0)
	if err != nil {
		if errors.Is(err, io.EOF) {
			sink.Skip(material.Invalid)
		} else {
			sink.Skip(material.Unavailable)
		}
		return nil
	}
	asset := "original"
	if folder := filepath.Dir(identity); folder != "." {
		asset = "folder:" + url.PathEscape(folder)
	}
	if format.contentType == "text/plain" {
		if info.Size() > 16<<20 {
			sink.Skip(material.Invalid)
			return nil
		}
		data, err := io.ReadAll(reader)
		if err != nil || !reader.unchanged() || !utf8.Valid(data) || bytes.ContainsRune(data, 0) {
			sink.Skip(material.Invalid)
			return nil
		}
		return sink.Add(material.File{SourceID: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(filepath.ToSlash(identity)))), AssetID: asset, Revision: info.ModTime().UTC().Format(time.RFC3339Nano), Name: name, ContentType: format.contentType, Kind: format.kind, Size: info.Size()}, bytes.NewReader(data))
	}
	valid, err := format.matches(file, prefix[:n], info.Size())
	if err != nil && !errors.Is(err, io.EOF) {
		sink.Skip(material.Unavailable)
		return nil
	}
	if !valid || err != nil {
		sink.Skip(material.Invalid)
		return nil
	}
	return sink.Add(material.File{
		SourceID:    fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(filepath.ToSlash(identity)))),
		AssetID:     asset,
		Revision:    info.ModTime().UTC().Format(time.RFC3339Nano),
		Name:        name,
		ContentType: format.contentType,
		Kind:        format.kind,
		Size:        info.Size(),
	}, reader)
}

type localFileReader struct {
	file *os.File
	root *os.Root
	name string
	info os.FileInfo
}

func (r *localFileReader) unchanged() bool {
	openInfo, err := r.file.Stat()
	if err != nil || !sameLocalFile(r.info, openInfo) {
		return false
	}
	pathInfo, err := r.root.Lstat(r.name)
	return err == nil && sameLocalFile(r.info, pathInfo)
}

func sameLocalFile(before, after os.FileInfo) bool {
	return after.Mode().IsRegular() && before.Mode() == after.Mode() &&
		os.SameFile(before, after) && before.Size() == after.Size() && before.ModTime().Equal(after.ModTime())
}

func (r *localFileReader) Read(p []byte) (int, error) {
	n, err := r.file.Read(p)
	if errors.Is(err, io.EOF) && !r.unchanged() {
		return n, errors.New("source file changed during capture")
	}
	return n, err
}

type localFormat struct {
	kind        string
	contentType string
}

var localFormats = map[string]localFormat{
	".mp3":  {"recording", "audio/mpeg"},
	".wav":  {"recording", "audio/wav"},
	".flac": {"recording", "audio/flac"},
	".ogg":  {"recording", "audio/ogg"},
	".opus": {"recording", "audio/ogg"},
	".m4a":  {"recording", "audio/mp4"},
	".mp4":  {"recording", "video/mp4"},
	".mov":  {"recording", "video/quicktime"},
	".webm": {"recording", "video/webm"},
	".png":  {"attachment", "image/png"},
	".jpg":  {"attachment", "image/jpeg"},
	".jpeg": {"attachment", "image/jpeg"},
	".gif":  {"attachment", "image/gif"},
	".webp": {"attachment", "image/webp"},
	".pdf":  {"attachment", "application/pdf"},
}

func (f localFormat) matches(file *os.File, head []byte, size int64) (bool, error) {
	detected := http.DetectContentType(head)
	switch f.contentType {
	case "application/pdf":
		return material.ValidPDF(file, size)
	case "image/jpeg":
		if detected != f.contentType || size < 12 {
			return false, nil
		}
		return localSuffix(file, size, 2, []byte{0xff, 0xd9})
	case "image/png":
		if detected != f.contentType || size < 45 || !bytes.Equal(head[8:16], []byte("\x00\x00\x00\x0dIHDR")) {
			return false, nil
		}
		return localSuffix(file, size, 12, []byte("\x00\x00\x00\x00IEND\xae\x42\x60\x82"))
	case "image/gif":
		if detected != f.contentType || size < 20 {
			return false, nil
		}
		return localSuffix(file, size, 1, []byte{0x3b})
	case "audio/wav":
		return detected == "audio/wave" && size >= 44 && riffSizeMatches(head, size), nil
	case "image/webp":
		return detected == f.contentType && size >= 20 && riffSizeMatches(head, size), nil
	case "audio/flac":
		return size > 42 && bytes.HasPrefix(head, []byte("fLaC")) && head[4]&0x7f == 0 &&
			bytes.Equal(head[5:8], []byte{0, 0, 34}), nil
	case "audio/mpeg":
		return mp3Header(file, head, size)
	case "audio/ogg":
		return detected == "application/ogg" && oggAudioHeader(head, size), nil
	case "video/webm":
		return detected == f.contentType && bytes.Contains(head, []byte("\x42\x82\x84webm")) &&
			bytes.Contains(head, []byte("\x18\x53\x80\x67")), nil
	case "audio/mp4", "video/mp4", "video/quicktime":
		return mp4Header(head, size, f.contentType), nil
	default:
		return false, nil
	}
}

func localSuffix(file *os.File, size int64, limit int, suffix []byte) (bool, error) {
	buf := make([]byte, int(min(size, int64(limit))))
	if _, err := file.ReadAt(buf, size-int64(len(buf))); err != nil {
		return false, err
	}
	return bytes.HasSuffix(buf, suffix), nil
}

func riffSizeMatches(head []byte, size int64) bool {
	return len(head) >= 12 && int64(binary.LittleEndian.Uint32(head[4:8]))+8 == size
}

func mp3Header(file *os.File, head []byte, size int64) (bool, error) {
	var start int64
	if bytes.HasPrefix(head, []byte("ID3")) {
		if len(head) < 10 || head[3] < 2 || head[3] > 4 {
			return false, nil
		}
		for _, b := range head[6:10] {
			if b&0x80 != 0 {
				return false, nil
			}
			start = start<<7 | int64(b)
		}
		start += 10
		if head[3] == 4 && head[5]&0x10 != 0 {
			start += 10
		}
	}
	if size-start < 24 {
		return false, nil
	}
	var frame [4]byte
	if _, err := file.ReadAt(frame[:], start); err != nil {
		return false, err
	}
	return frame[0] == 0xff && frame[1]&0xe0 == 0xe0 && frame[1]&0x18 != 0x08 &&
		frame[1]&0x06 != 0 && frame[2]>>4 > 0 && frame[2]>>4 < 15 && frame[2]&0x0c != 0x0c, nil
}

func oggAudioHeader(head []byte, size int64) bool {
	if len(head) < 28 || head[4] != 0 || head[5]&2 == 0 || head[26] == 0 {
		return false
	}
	start := 27 + int(head[26])
	if start >= len(head) {
		return false
	}
	end := start
	for _, length := range head[27:start] {
		end += int(length)
	}
	if end <= start || int64(end) > size {
		return false
	}
	body := head[start:min(end, len(head))]
	return bytes.HasPrefix(body, []byte("OpusHead")) || bytes.HasPrefix(body, []byte("\x01vorbis")) ||
		bytes.HasPrefix(body, []byte("\x7fFLAC")) || bytes.HasPrefix(body, []byte("Speex   "))
}

func mp4Header(head []byte, size int64, contentType string) bool {
	if len(head) < 24 || string(head[4:8]) != "ftyp" {
		return false
	}
	boxSize := int64(binary.BigEndian.Uint32(head[:4]))
	if boxSize < 16 || boxSize%4 != 0 || boxSize > int64(len(head)) || boxSize+8 > size {
		return false
	}
	major := string(head[8:12])
	if contentType == "video/quicktime" || major == "qt  " {
		return contentType == "video/quicktime" && major == "qt  "
	}
	for offset := 8; int64(offset)+4 <= boxSize; offset += 4 {
		if offset == 12 {
			continue
		}
		brand := string(head[offset : offset+4])
		switch brand {
		case "isom", "iso2", "mp41", "mp42", "avc1", "dash":
			return true
		case "M4A ", "M4B ":
			if contentType == "audio/mp4" {
				return true
			}
		}
	}
	return false
}
