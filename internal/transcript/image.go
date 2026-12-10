package transcript

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// ErrImageNotFound means the Image ID names no human prompt image on the
// Session's active branch.
var ErrImageNotFound = errors.New("找不到该图片")

// PromptImage is one image a human attached to a prompt in the TUI. The page
// shows it in the image strip above the terminal. The image bytes are served
// separately by ID so the list stays small: transcripts hold base64 copies of
// every image, and a page that loads a dozen of them at once would be megabytes.
type PromptImage struct {
	// ID is stable for the image's place in the active branch: a page that
	// reloads the list gets the same IDs for the same images.
	ID        string `json:"id"`
	MediaType string `json:"mediaType"`
	Size      int64  `json:"size"`
	// Timestamp is the prompt event's timestamp when the transcript has one.
	Timestamp string `json:"timestamp,omitempty"`
	// Message is the text the human sent together with the image, cut to one
	// short line for the thumbnail caption.
	Message string `json:"message,omitempty"`
}

// BuildImages lists the newest prompt images in a Session's transcript. It
// never fails: a Session without a transcript, an unknown Claude Session ID or
// an unreadable file simply has no images to show. Only images a human attached
// are listed: tool results, sidechains (subagents), meta events and abandoned
// rewinds are left out, because the image strip answers "what did I insert into
// this conversation?".
func BuildImages(opts Options) []PromptImage {
	if opts.SessionID == "" {
		return []PromptImage{}
	}
	path, err := Locate(opts.ProjectsDir, opts.Cwd, opts.SessionID)
	if err != nil {
		return []PromptImage{}
	}
	images, err := ListImages(path, opts.Limit)
	if err != nil {
		return []PromptImage{}
	}
	return images
}

// ListImages reads the transcript at path and returns up to limit prompt
// images, newest first. Only the active branch counts, the same rule Timeline
// rendering uses, so a rewound prompt's image does not linger.
func ListImages(path string, limit int) ([]PromptImage, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	images, _, err := scanImages(f)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = DefaultImageLimit
	}
	if limit > MaxImageLimit {
		limit = MaxImageLimit
	}
	if len(images) > limit {
		images = images[len(images)-limit:]
	}
	out := make([]PromptImage, len(images))
	for i, im := range images {
		out[len(images)-1-i] = im.ref
	}
	return out, nil
}

// ReadImage returns one prompt image's decoded bytes and media type. The whole
// transcript is rescanned on purpose: it guarantees the ID belongs to the
// active branch, so an image from a rewound or sidechain event can never be
// served just because its ID was guessed.
func ReadImage(path, id string) ([]byte, string, error) {
	if !validImageID(id) {
		return nil, "", fmt.Errorf("%w: 非法的图片 ID", ErrImageNotFound)
	}
	offsetStr, indexStr, _ := strings.Cut(strings.TrimPrefix(id, "img-"), "-")
	offset, err := strconv.ParseInt(offsetStr, 10, 64)
	if err != nil || offset < 0 {
		return nil, "", fmt.Errorf("%w: 非法的图片 ID", ErrImageNotFound)
	}
	index, err := strconv.Atoi(indexStr)
	if err != nil || index < 0 {
		return nil, "", fmt.Errorf("%w: 非法的图片 ID", ErrImageNotFound)
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	_, byID, err := scanImages(f)
	if err != nil {
		return nil, "", err
	}
	im, ok := byID[id]
	if !ok || im.attr.Offset != offset || im.attr.Index != index {
		return nil, "", fmt.Errorf("%w: %s", ErrImageNotFound, id)
	}

	line, err := readLineAt(f, offset)
	if err != nil {
		return nil, "", err
	}
	var env envelope
	if json.Unmarshal(line, &env) != nil {
		return nil, "", fmt.Errorf("%w: %s", ErrImageNotFound, id)
	}
	var msg message
	if len(env.Message) == 0 || json.Unmarshal(env.Message, &msg) != nil {
		return nil, "", fmt.Errorf("%w: %s", ErrImageNotFound, id)
	}
	_, blocks := parseContent(msg.Content)
	return decodeImage(blocks, index)
}

// imageRef is one prompt image's metadata and the location its bytes decode
// from.
type imageRef struct {
	ref  PromptImage
	attr imageAttr
}

type imageAttr struct {
	Offset int64
	Index  int
}

// scanImages parses the transcript once and returns prompt images in file
// order with their attributes, plus the same set keyed by ID.
func scanImages(r io.Reader) ([]imageRef, map[string]imageRef, error) {
	events, _ := readEvents(r)
	reachable := reachableSet(events)
	var images []imageRef
	byID := make(map[string]imageRef)
	for _, ev := range events {
		if ev.Type != "user" || ev.IsSidechain {
			continue
		}
		if ev.UUID != "" && reachable != nil && !reachable[ev.UUID] {
			continue
		}
		if !hasHumanImage(ev) {
			continue
		}
		captionText, _ := humanText(ev)
		caption := oneLine(captionText)
		seen := false
		for i, b := range ev.Blocks {
			mt := imageMediaType(b)
			if !validImageMediaType(mt) || b.Source == nil || b.Source.Data == "" {
				continue
			}
			ref := PromptImage{
				ID:        imageID(ev.Offset, i),
				MediaType: mt,
				Size:      base64DecodedSize(b.Source.Data),
				Timestamp: ev.Timestamp,
			}
			if !seen {
				ref.Message = caption
				seen = true
			}
			im := imageRef{ref: ref, attr: imageAttr{Offset: ev.Offset, Index: i}}
			images = append(images, im)
			byID[ref.ID] = im
		}
	}
	return images, byID, nil
}

// hasHumanImage reports whether the event is a prompt a human typed or pasted,
// carrying at least one image block. It mirrors the Timeline's isHumanPrompt
// rule so images from tool results and hook-generated prompts stay out.
func hasHumanImage(ev parsedEvent) bool {
	if !isHumanPrompt(ev) {
		return false
	}
	for _, b := range ev.Blocks {
		if b.Type == "image" {
			return true
		}
	}
	return false
}

// decodeImage pulls block index i from the event's content and decodes it.
func decodeImage(blocks []block, index int) ([]byte, string, error) {
	if index >= len(blocks) || blocks[index].Type != "image" {
		return nil, "", ErrImageNotFound
	}
	src := blocks[index].Source
	if src == nil || src.Data == "" || src.Type != "base64" {
		return nil, "", ErrImageNotFound
	}
	mt := imageMediaType(blocks[index])
	if !validImageMediaType(mt) {
		return nil, "", ErrImageNotFound
	}
	if base64DecodedSize(src.Data) > MaxImageBytes {
		return nil, "", ErrImageNotFound
	}
	data, err := base64.StdEncoding.DecodeString(src.Data)
	if err != nil {
		return nil, "", fmt.Errorf("解码图片失败: %w", err)
	}
	if len(data) == 0 || len(data) > MaxImageBytes {
		return nil, "", ErrImageNotFound
	}
	return data, mt, nil
}

// imageMediaTypes is the set Claude Code accepts for pasted images. An unknown
// type is refused rather than served: the response's Content-Type is what makes
// the browser decode it, and a wrong type could be sniffed as script-capable.
var imageMediaTypes = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/gif":  true,
	"image/webp": true,
}

func imageMediaType(b block) string {
	if b.Source == nil {
		return ""
	}
	return b.Source.MediaType
}

func validImageMediaType(mt string) bool {
	return imageMediaTypes[mt]
}

// imageID encodes where an image lives in the transcript. Using the line's
// byte offset and the block's index in content makes the ID stable across
// reloads and lookups cheap: ReadImage seeks straight to the line.
func imageID(offset int64, index int) string {
	return "img-" + strconv.FormatInt(offset, 10) + "-" + strconv.Itoa(index)
}

func validImageID(id string) bool {
	rest, ok := strings.CutPrefix(id, "img-")
	if !ok {
		return false
	}
	offset, index, ok := strings.Cut(rest, "-")
	if !ok {
		return false
	}
	for _, s := range []string{offset, index} {
		if s == "" {
			return false
		}
		for _, c := range s {
			if c < '0' || c > '9' {
				return false
			}
		}
	}
	return true
}

// base64DecodedSize is the decoded length of standard base64 without decoding
// it; the list only needs the size and no bytes.
func base64DecodedSize(s string) int64 {
	if s == "" {
		return 0
	}
	n := int64(len(s))
	padding := int64(0)
	if strings.HasSuffix(s, "==") {
		padding = 2
	} else if strings.HasSuffix(s, "=") {
		padding = 1
	}
	return n/4*3 - padding
}

func oneLine(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if r := []rune(text); len(r) > 140 {
		text = string(r[:140]) + "…"
	}
	return text
}

// readLineAt returns the transcript line that starts at byte offset. The offset
// comes from readEvents, so it always lands on a line boundary; the line still
// has to be trimmed of NUL padding exactly as readEvents does.
func readLineAt(f *os.File, offset int64) ([]byte, error) {
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, err
	}
	br := bufio.NewReaderSize(f, 64*1024)
	line, err := br.ReadBytes('\n')
	if len(line) == 0 && err != nil {
		return nil, err
	}
	if i := bytes.IndexByte(line, 0); i >= 0 {
		line = line[:i]
	}
	return bytes.TrimSpace(line), nil
}
