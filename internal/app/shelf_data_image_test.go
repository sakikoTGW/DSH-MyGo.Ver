package app

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"net/url"
	"slices"
	"strings"
	"testing"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func TestShelfDataImageDropLargePNG(t *testing.T) {
	s := shelfDesktopFixture(t)
	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.NoCompression}
	if err := encoder.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 384, 256))); err != nil {
		t.Fatal(err)
	}
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	if len(uri) <= 256<<10 {
		t.Fatal("fixture must exceed the former text limit")
	}
	origin := shelf.Origin{Session: "sample", Conversation: "试验素材"}
	s.gather(shelfDrag{external: transfer.TextData(uri), origin: origin})
	items := s.selected()
	if len(items) != 1 || items[0].Kind != shelf.Image || items[0].Text != "" || items[0].Origin != origin ||
		items[0].Name != "image.png" || !shelf.ValidAsset(items[0].Asset) {
		t.Fatalf("expected an owned image, got %d items, %q", len(items), s.status)
	}
	item := items[0]
	path := s.files.path(item)
	checkShelfObject(t, path, buf.Bytes())
	if s.picture(item, false) == nil || s.picture(item, true) == nil {
		t.Fatal("missing thumbnail or image preview")
	}
	out, err := s.app.shelfData(items)
	if err != nil {
		t.Fatal(err)
	}
	if paths, err := out.Files(); err != nil || !slices.Equal(paths, []string{path}) {
		t.Fatalf("could not drag the original out as a file: %v, %v", paths, err)
	}
}

func TestShelfDataImagePasteRepresentations(t *testing.T) {
	picture := composerClipboardTestPNG(t)
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(picture)
	markup := []byte(`<div><!--StartFragment--><a href="https://example.invalid"><IMG alt="图" SRC='` +
		strings.ReplaceAll(uri, "+", "&#43;") + `'></a><!--EndFragment--></div>`)
	for name, data := range map[string]transfer.Data{
		"text":        transfer.TextData(" \n" + uri + "\r\n"),
		"uri-list":    transfer.New(transfer.NewItem(transfer.Bytes(transfer.URIList, []byte(uri+"\r\n")))),
		"html":        transfer.New(transfer.NewItem(transfer.Bytes(transfer.HTML, markup))),
		"text-markup": transfer.TextData(string(markup)),
		"browser":     transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte("image.png")), transfer.Bytes(transfer.HTML, markup))),
		"wrapped": transfer.TextData("DATA:IMAGE/PNG;BASE64," + base64.RawStdEncoding.EncodeToString(picture)[:32] +
			"\r\n" + base64.RawStdEncoding.EncodeToString(picture)[32:]),
	} {
		t.Run(name, func(t *testing.T) {
			s := shelfDesktopFixture(t)
			v := ui.NewTester(s.view, shelfWidth, shelfHeight)
			v.SetClipboardData(data)
			v.Key(ui.Cmd, ui.KeyV)
			items := s.selected()
			if len(items) != 1 || items[0].Kind != shelf.Image || items[0].Text != "" || s.picture(items[0], true) == nil {
				t.Fatalf("paste did not produce one previewable image: %d items, %q", len(items), s.status)
			}
			checkShelfObject(t, s.files.path(items[0]), picture)
			if len(v.OpenedURLs()) != 0 {
				t.Fatal("paste opened an external link")
			}
		})
	}
}

func TestShelfDataImageValidationAndPlainText(t *testing.T) {
	s := shelfDesktopFixture(t)
	read := func(data transfer.Data) (shelf.Collection, error) {
		return s.readTransfer(t.Context(), shelfDrag{external: data}, fileSourcePolicy{})
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 7, 5)), nil); err != nil {
		t.Fatal(err)
	}
	photo, err := read(transfer.TextData("data:image/jpeg," + url.PathEscape(jpg.String())))
	if err != nil || len(photo) != 1 || photo[0].Kind != shelf.Image {
		t.Fatal("failed to decode a percent-encoded JPEG", err)
	}
	checkShelfObject(t, s.files.path(photo[0]), jpg.Bytes())
	s.files.publish(photo)
	encoded := base64.StdEncoding.EncodeToString(composerClipboardTestPNG(t))
	for _, bad := range []string{
		"data:image/png;base64,%%%%", "data:image/png;base64," + encoded[:32],
		"data:image/jpeg;base64," + encoded, "data:image/svg+xml,<svg/>",
		`<img src="data:image/png;base64,ZmFrZQ==">`,
	} {
		if items, err := read(transfer.TextData(bad)); !errors.Is(err, errShelfImage) || len(items) != 0 {
			t.Fatalf("accepted invalid image, %d items and error %v", len(items), err)
		}
	}
	for _, text := range []string{
		"   原文\n  保留缩进\n", "这是一段代码 data:image/png;base64," + encoded,
		`<img src="https://example.invalid/request.png">`,
		`<p>图文并列<img src="data:image/png;base64,` + encoded + `"></p>`,
	} {
		data := transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte(text)), transfer.Bytes(transfer.HTML, []byte("<p>正文</p>"))))
		items, err := read(data)
		if err != nil || len(items) != 1 || items[0].Kind != shelf.Text || items[0].Text != text {
			t.Fatalf("changed a plain text selection: %q, %v", text, err)
		}
	}
}

func TestShelfDataImageExtractLegacyCopy(t *testing.T) {
	s := shelfDesktopFixture(t)
	pngBytes := composerClipboardTestPNG(t)
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	if !s.collect(shelf.Collection{{Kind: shelf.Text, Name: "旧图片", Text: uri, Pinned: true}}, false) {
		t.Fatal(s.status)
	}
	old := s.book.Items[0]
	v := ui.NewTester(s.view, shelfWidth, shelfHeight)
	if len(s.book.Items) != 1 {
		t.Fatal("showing a text item must not extract it automatically")
	}
	if err := v.RightClick("取消选择 旧图片"); err != nil {
		t.Fatal(err, v.Texts())
	}
	if err := v.ChooseMenuItem("提取图片副本"); err != nil {
		t.Fatal(err, v.Menu())
	}
	if original, ok := s.book.Items.Get(old.ID); !ok || original.Text != uri || !original.Pinned || original.Kind != shelf.Text {
		t.Fatal("extracting an image changed its source text")
	}
	if len(s.book.Items) != 2 || s.book.Items[0].Kind != shelf.Image || !s.book.Items[0].Pinned {
		t.Fatalf("expected a separate pinned image, got %d items, %q", len(s.book.Items), s.status)
	}
	checkShelfObject(t, s.files.path(s.book.Items[0]), pngBytes)
}
