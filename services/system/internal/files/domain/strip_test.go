package domain

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

// JPEG の区画を作る（長さは見出しの 2 バイトを含む）。
func jpegSeg(marker byte, body ...byte) []byte {
	n := len(body) + 2
	return append([]byte{0xFF, marker, byte(n >> 8), byte(n)}, body...)
}

// 付属情報（APP1 Exif、COM、APP13）を含む最小の JPEG。
// 残すべきもの: SOI、APP0（JFIF）、DQT、SOF0、DHT、SOS、中身（FF00 と RST を含む）、EOI。
func craftJPEG() (in, want []byte) {
	soi := []byte{0xFF, 0xD8}
	app0 := jpegSeg(0xE0, 'J', 'F', 'I', 'F', 0, 1, 1, 0, 0, 1, 0, 1, 0, 0)
	app1 := jpegSeg(0xE1, 'E', 'x', 'i', 'f', 0, 0, 'G', 'P', 'S', 'X')
	com := jpegSeg(0xFE, 'p', 'r', 'i', 'v', 'a', 't', 'e')
	app13 := jpegSeg(0xED, 'P', 'h', 'o', 't', 'o', 's', 'h', 'o', 'p')
	dqt := jpegSeg(0xDB, 0, 1, 2, 3)
	sof := jpegSeg(0xC0, 8, 0, 1, 0, 1, 1, 1, 0x11, 0)
	dht := jpegSeg(0xC4, 0, 1, 2)
	sos := jpegSeg(0xDA, 1, 1, 0, 0, 0x3F, 0)
	scan := []byte{0x12, 0xFF, 0x00, 0x34, 0xFF, 0xD0, 0x56}
	eoi := []byte{0xFF, 0xD9}
	in = concat(soi, app0, app1, com, dqt, sof, dht, app13, sos, scan, eoi)
	want = concat(soi, app0, dqt, sof, dht, sos, scan, eoi)
	return in, want
}

func concat(parts ...[]byte) []byte {
	var b []byte
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}

func TestStripJPEGDropsOnlyMetadataSegments(t *testing.T) {
	in, want := craftJPEG()
	got, err := StripMetadata("jpeg", in)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("JPEG の付属情報を落とした結果が違う\n got %x\nwant %x", got, want)
	}
	if bytes.Contains(got, []byte("Exif")) || bytes.Contains(got, []byte("private")) || bytes.Contains(got, []byte("Photoshop")) {
		t.Fatal("付属情報が残った")
	}
}

func TestStripJPEGRejectsBrokenInput(t *testing.T) {
	in, _ := craftJPEG()
	cases := map[string][]byte{
		"EOI なし":     in[:len(in)-2],
		"途中で切れた区画":   in[:10],
		"SOI なし":     append([]byte{0x00}, in[1:]...),
		"区画の長さが長すぎる": {0xFF, 0xD8, 0xFF, 0xE0, 0xFF, 0xFF},
	}
	for name, data := range cases {
		if _, err := StripMetadata("jpeg", data); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("%s: err = %v, want ErrNotAllowed", name, err)
		}
	}
}

// PNG の区画: 長さ・型・中身・CRC（CRC は検査しないので適当な値）。
func pngChunk(typ string, body []byte, crc byte) []byte {
	b := make([]byte, 4)
	binary.BigEndian.PutUint32(b, uint32(len(body)))
	b = append(b, typ...)
	b = append(b, body...)
	return append(b, crc, crc, crc, crc)
}

func craftPNG() (in, want []byte) {
	sig := []byte("\x89PNG\r\n\x1a\n")
	ihdr := pngChunk("IHDR", []byte{0, 0, 0, 1, 0, 0, 0, 1, 8, 2, 0, 0, 0}, 0x11)
	text := pngChunk("tEXt", []byte("Author\x00someone"), 0x22)
	exif := pngChunk("eXIf", []byte("MM\x00*"), 0x33)
	ztxt := pngChunk("zTXt", []byte("x\x00y"), 0x44)
	itxt := pngChunk("iTXt", []byte("z"), 0x55)
	time := pngChunk("tIME", []byte{7, 230, 12, 31, 23, 59, 59}, 0x66)
	idat := pngChunk("IDAT", []byte{1, 2, 3}, 0x77)
	iend := pngChunk("IEND", nil, 0x88)
	in = concat(sig, ihdr, text, exif, ztxt, itxt, time, idat, iend, []byte("trailing"))
	want = concat(sig, ihdr, idat, iend)
	return in, want
}

func TestStripPNGDropsTextChunksKeepsRest(t *testing.T) {
	in, want := craftPNG()
	got, err := StripMetadata("png", in)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("PNG の結果が違う\n got %x\nwant %x", got, want)
	}
}

func TestStripPNGRejectsTruncated(t *testing.T) {
	in, _ := craftPNG()
	if _, err := StripMetadata("png", in[:len(in)-20]); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("途中で切れた PNG: %v", err)
	}
}

// WebP: VP8X（EXIF と XMP の旗を立てたもの）、VP8 の画素（奇数長で詰め物つき）、EXIF、XMP（奇数長）。
func riffChunk(id string, body []byte) []byte {
	b := []byte(id)
	var n [4]byte
	binary.LittleEndian.PutUint32(n[:], uint32(len(body)))
	b = append(b, n[:]...)
	b = append(b, body...)
	if len(body)%2 == 1 {
		b = append(b, 0)
	}
	return b
}

func riffFile(chunks ...[]byte) []byte {
	body := append([]byte("WEBP"), concat(chunks...)...)
	out := []byte("RIFF")
	var n [4]byte
	binary.LittleEndian.PutUint32(n[:], uint32(len(body)))
	out = append(out, n[:]...)
	return append(out, body...)
}

func TestStripWebPDropsEXIFAndXMPAndClearsFlags(t *testing.T) {
	vp8x := riffChunk("VP8X", []byte{0x0C | 0x10, 0, 0, 0, 0, 0, 0, 0, 0, 0}) // 0x10 は透明、0x0C は EXIF と XMP
	vp8 := riffChunk("VP8 ", []byte{1, 2, 3})                                 // 奇数長
	exif := riffChunk("EXIF", []byte("Exif\x00\x00ab"))
	xmp := riffChunk("XMP ", []byte("<x/>"))
	xmpOdd := riffChunk("XMP ", []byte("<xy/>"))
	in := riffFile(vp8x, exif, vp8, xmp, xmpOdd)
	got, err := StripMetadata("webp", in)
	if err != nil {
		t.Fatal(err)
	}
	wantVP8X := riffChunk("VP8X", []byte{0x10, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	want := riffFile(wantVP8X, vp8)
	if !bytes.Equal(got, want) {
		t.Fatalf("WebP の結果が違う\n got %x\nwant %x", got, want)
	}
	if binary.LittleEndian.Uint32(got[4:8]) != uint32(len(got)-8) {
		t.Fatal("RIFF の大きさが直っていない")
	}
}

func TestStripWebPRejectsBrokenRIFF(t *testing.T) {
	in := riffFile(riffChunk("VP8 ", []byte{1, 2, 3, 4}))
	if _, err := StripMetadata("webp", in[:len(in)-3]); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("大きさが合わない WebP: %v", err)
	}
}

// HEIC と、画像でない種類は中身のまま。
func TestStripLeavesOtherKindsAlone(t *testing.T) {
	data := []byte("%PDF-1.7 x")
	for _, kind := range []string{"pdf", "docx", "heic"} {
		got, err := StripMetadata(kind, data)
		if err != nil || !bytes.Equal(got, data) {
			t.Errorf("%s: %q %v", kind, got, err)
		}
	}
}
