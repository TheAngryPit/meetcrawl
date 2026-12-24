package split

import (
	"fmt"
	"regexp"
	"strings"
)

const FlagNotesOnly = "notes-only"

type Result struct {
	NotesText      string
	TranscriptText string
	Flags          []string
}

const tabEmoji = `(?:[\p{So}\p{Sk}]\x{FE0F}?\s*)?`

var (
	markdownNotesHeading = regexp.MustCompile(`(?im)^#\s*\*{0,2}\s*` + tabEmoji + `(Observações|Notes(?:\s+by\s+Gemini)?)\s*\*{0,2}\s*$`)
	markdownTranscript   = regexp.MustCompile(`(?im)^#\s*\*{0,2}\s*` + tabEmoji + `(Transcrição|Transcript)\s*\*{0,2}\s*$`)
	plainNotesLine       = regexp.MustCompile(`(?im)^\s*` + tabEmoji + `(Observações|Notes(?:\s+by\s+Gemini)?)\s*$`)
	plainTranscriptLine  = regexp.MustCompile(`(?im)^\s*` + tabEmoji + `(Transcrição|Transcript)\s*$`)
	singleTabDate        = regexp.MustCompile(`(?i)^(?:[\p{L}]+\.? [0-9]{1,2}, [0-9]{4}|[0-9]{1,2} de [\p{L}]+\.? de [0-9]{4})$`)
	singleTabHeading     = regexp.MustCompile(`(?m)^##[ \t]+([^\r\n]+)[ \t]*\r?$`)
	singleTabTranscript  = regexp.MustCompile(`(?i)^(.*?)[ \t]+(?:\\?-|–)[ \t]+Transcrição$`)
	singleTabSummary     = regexp.MustCompile(`(?im)^###[ \t]+(?:\*\*)?Resumo(?:\*\*)?[ \t]*\r?$`)
	singleTabDetails     = regexp.MustCompile(`(?im)^###[ \t]+(?:\*\*)?Detalhes(?:\*\*)?[ \t]*\r?$`)
	singleTabTimestamp   = regexp.MustCompile(`(?m)^###[ \t]+(?:\*\*)?[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\*\*)?(?:[ \t]+[^\r\n]+)?[ \t]*\r?$`)
)

// Parse prefers markdown export text and falls back to text/plain.
func Parse(markdown, plain string) (Result, error) {
	res, _, err := ParseWithFormat(markdown, plain)
	return res, err
}

// ParseWithFormat splits export text and reports whether markdown or plain matched.
func ParseWithFormat(markdown, plain string) (Result, string, error) {
	if body := strings.TrimSpace(markdown); body != "" {
		if res, err := ParseMarkdown(body); err == nil || strings.TrimSpace(plain) == "" {
			return res, "markdown", err
		}
	}
	if body := strings.TrimSpace(plain); body != "" {
		res, err := ParsePlain(body)
		if err != nil {
			return Result{}, "", err
		}
		return res, "plain", nil
	}
	return Result{}, "", fmt.Errorf("gemini export: empty body")
}

// ParseMarkdown splits a Drive text/markdown export body.
func ParseMarkdown(body string) (Result, error) {
	return parseMarkdown(body)
}

// ParsePlain splits a Drive text/plain export body.
func ParsePlain(body string) (Result, error) {
	return parsePlain(body)
}

func parseMarkdown(body string) (Result, error) {
	body = strings.TrimPrefix(body, "\ufeff")
	notesIdx := findIndex(markdownNotesHeading, body)
	transIdx := findIndex(markdownTranscript, body)
	if notesIdx < 0 && transIdx < 0 {
		if res, ok := parseSingleTab(body); ok {
			return res, nil
		}
	}
	return finalizeSplit(body, notesIdx, transIdx, markdownNotesHeading, markdownTranscript)
}

// Some Google Docs exports omit tab headings and concatenate both sections.
// Require the date, matching meeting titles and section markers before splitting.
func parseSingleTab(body string) (Result, bool) {
	firstLine, _, _ := strings.Cut(body, "\n")
	if !singleTabDate.MatchString(strings.TrimSpace(firstLine)) {
		return Result{}, false
	}
	headings := singleTabHeading.FindAllStringSubmatchIndex(body, -1)
	if len(headings) < 2 {
		return Result{}, false
	}
	title := strings.TrimSpace(strings.Trim(strings.TrimSpace(body[headings[0][2]:headings[0][3]]), "*"))
	if title == "" {
		return Result{}, false
	}
	boundary := -1
	for _, h := range headings[1:] {
		text := strings.TrimSpace(strings.Trim(strings.TrimSpace(body[h[2]:h[3]]), "*"))
		match := singleTabTranscript.FindStringSubmatch(text)
		if match == nil {
			continue
		}
		if boundary >= 0 || strings.TrimSpace(strings.Trim(match[1], "*")) != title {
			return Result{}, false
		}
		boundary = h[0]
	}
	if boundary < 0 {
		return Result{}, false
	}
	notes := strings.TrimSpace(body[:boundary])
	transcript := strings.TrimSpace(body[boundary:])
	summary := singleTabSummary.FindStringIndex(notes)
	details := singleTabDetails.FindStringIndex(notes)
	timestamp := singleTabTimestamp.FindStringIndex(transcript)
	if summary == nil || details == nil || timestamp == nil || summary[0] >= details[0] ||
		strings.TrimSpace(notes[summary[1]:details[0]]) == "" ||
		strings.TrimSpace(notes[details[1]:]) == "" || strings.TrimSpace(transcript[timestamp[1]:]) == "" {
		return Result{}, false
	}
	return Result{NotesText: notes, TranscriptText: transcript}, true
}

func parsePlain(body string) (Result, error) {
	body = strings.TrimPrefix(body, "\ufeff")
	body = strings.ReplaceAll(body, "\r\n", "\n")
	notesIdx := findIndex(plainNotesLine, body)
	transIdx := findIndex(plainTranscriptLine, body)
	return finalizeSplit(body, notesIdx, transIdx, plainNotesLine, plainTranscriptLine)
}

func findIndex(re *regexp.Regexp, body string) int {
	loc := re.FindStringIndex(body)
	if loc == nil {
		return -1
	}
	return loc[0]
}

func finalizeSplit(body string, notesIdx, transIdx int, notesRe, transRe *regexp.Regexp) (Result, error) {
	if notesIdx < 0 && transIdx < 0 {
		return Result{}, fmt.Errorf("unsupported_schema: missing gemini tab markers")
	}
	if notesIdx < 0 {
		return Result{}, fmt.Errorf("unsupported_schema: missing notes tab marker")
	}
	var res Result
	if transIdx >= 0 && transIdx > notesIdx {
		res.NotesText = strings.TrimSpace(body[notesIdx:transIdx])
		res.TranscriptText = strings.TrimSpace(body[transIdx:])
	} else {
		res.NotesText = strings.TrimSpace(body[notesIdx:])
		res.Flags = append(res.Flags, FlagNotesOnly)
	}
	res.NotesText = stripMarkerLine(res.NotesText, notesRe)
	if res.TranscriptText != "" {
		res.TranscriptText = stripMarkerLine(res.TranscriptText, transRe)
	}
	if res.NotesText == "" {
		return Result{}, fmt.Errorf("unsupported_schema: empty notes section")
	}
	return res, nil
}

func stripMarkerLine(section string, re *regexp.Regexp) string {
	section = strings.TrimSpace(section)
	loc := re.FindStringIndex(section)
	if loc == nil || loc[0] != 0 {
		return section
	}
	return strings.TrimSpace(section[loc[1]:])
}
