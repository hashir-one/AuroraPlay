package catalog

import (
	"testing"

	"github.com/gotd/td/tg"
)

func TestIsVideoContainerMessage(t *testing.T) {
	makeDoc := func(mime, name string) *tg.Message {
		attrs := []tg.DocumentAttributeClass{}
		if name != "" {
			attrs = append(attrs, &tg.DocumentAttributeFilename{FileName: name})
		}
		return &tg.Message{
			ID: 1,
			Media: &tg.MessageMediaDocument{
				Document: &tg.Document{
					ID:         123,
					Size:       50 * 1024 * 1024,
					MimeType:   mime,
					Attributes: attrs,
				},
			},
		}
	}

	if !IsVideoContainerMessage(makeDoc("video/mp4", "movie.mp4")) {
		t.Fatal("expected video/mp4 accepted")
	}
	if !IsVideoContainerMessage(makeDoc("application/octet-stream", "Show.S01E01.1080p.mkv")) {
		t.Fatal("expected .mkv octet-stream accepted")
	}
	if IsVideoContainerMessage(makeDoc("application/json", "aurora_index.json")) {
		t.Fatal("expected aurora_index.json rejected")
	}
	if IsVideoContainerMessage(makeDoc("image/jpeg", "poster.jpg")) {
		t.Fatal("expected jpeg rejected")
	}
	if IsVideoContainerMessage(&tg.Message{ID: 2, Media: &tg.MessageMediaPhoto{}}) {
		t.Fatal("expected photo rejected")
	}
	if IsVideoContainerMessage(&tg.Message{ID: 3, Message: "AP-ABCD-1234"}) {
		t.Fatal("expected plain text rejected")
	}
}
