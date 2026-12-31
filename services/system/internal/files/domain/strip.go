package domain

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

// StripMetadata は画像から位置・機材・著作などの付属情報（メタデータ）を落とす（11-FR-52）。
// 画素の中身は変えない（損失なし）。種類が画像でなければ、そのまま返す。
// 解析できない中身は ErrNotAllowed にし、付属情報の残った元の中身は保存しない。
func StripMetadata(kind string, data []byte) ([]byte, error) {
	switch kind {
	case "jpeg":
		return stripJPEG(data)
	case "png":
		return stripPNG(data)
	case "webp":
		return stripWebP(data)
	case "heic":
		// TODO: HEIC は JPEG に変換してから落とす必要がある（変換には実行環境のライブラリがいる）。今はそのまま保存する。
		return data, nil
	}
	return data, nil
}

// JPEG の付属情報の区画: APP1（Exif・XMP）、APP13（IPTC・Photoshop）、COM（コメント）。
const (
	jpegAPP1  = 0xE1
	jpegAPP13 = 0xED
	jpegCOM   = 0xFE
	jpegSOS   = 0xDA
	jpegEOI   = 0xD9
)

// stripJPEG は付属情報の区画を外す。ほかの区画と、エントロピー符号化の中身は元のまま残す。
// EOI の後ろの余りは中身の一部ではないので落とす。
func stripJPEG(data []byte) ([]byte, error) {
	bad := func(why string) error { return fmt.Errorf("%w: broken JPEG (%s)", ErrNotAllowed, why) }
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return nil, bad("no SOI")
	}
	out := make([]byte, 0, len(data))
	out = append(out, 0xFF, 0xD8)
	i := 2
	for {
		if i+1 >= len(data) {
			return nil, bad("no EOI")
		}
		if data[i] != 0xFF {
			return nil, bad("marker expected")
		}
		m := data[i+1]
		if m == 0xFF { // 詰め物の FF
			i++
			continue
		}
		if m == jpegEOI {
			return append(out, 0xFF, jpegEOI), nil
		}
		// 単独の区画（RST・TEM）は長さがない
		if m == 0x01 || (m >= 0xD0 && m <= 0xD7) {
			out = append(out, data[i], m)
			i += 2
			continue
		}
		if i+4 > len(data) {
			return nil, bad("short segment")
		}
		n := int(binary.BigEndian.Uint16(data[i+2 : i+4]))
		if n < 2 || i+2+n > len(data) {
			return nil, bad("bad segment length")
		}
		seg := data[i : i+2+n]
		if m != jpegAPP1 && m != jpegAPP13 && m != jpegCOM {
			out = append(out, seg...)
		}
		i += 2 + n
		if m != jpegSOS {
			continue
		}
		// SOS の後はエントロピー符号化の中身。FF00 と RST は中身の一部。次の区画（FF の後が 00 でも RST でもない）で終わる。
		j := i
		for {
			if j+1 >= len(data) {
				return nil, bad("scan runs past the end")
			}
			if data[j] != 0xFF {
				j++
				continue
			}
			nx := data[j+1]
			if nx == 0x00 || (nx >= 0xD0 && nx <= 0xD7) {
				j += 2
				continue
			}
			if nx == 0xFF {
				j++
				continue
			}
			break
		}
		out = append(out, data[i:j]...)
		i = j
	}
}

// PNG の区画のうち、付属情報だけを落とす。
var pngDropChunks = map[string]bool{"eXIf": true, "tEXt": true, "zTXt": true, "iTXt": true, "tIME": true}

// stripPNG は付属情報の区画を外す。残す区画は CRC も含めて元のまま。IEND の後ろの余りは落とす。
func stripPNG(data []byte) ([]byte, error) {
	const sig = "\x89PNG\r\n\x1a\n"
	bad := func(why string) error { return fmt.Errorf("%w: broken PNG (%s)", ErrNotAllowed, why) }
	if !bytes.HasPrefix(data, []byte(sig)) {
		return nil, bad("no signature")
	}
	out := make([]byte, 0, len(data))
	out = append(out, sig...)
	i := len(sig)
	for {
		if i+8 > len(data) {
			return nil, bad("short chunk header")
		}
		n := int(binary.BigEndian.Uint32(data[i : i+4]))
		typ := string(data[i+4 : i+8])
		end := i + 8 + n + 4 // 長さ・型・中身・CRC
		if n < 0 || end > len(data) || end < i {
			return nil, bad("bad chunk length")
		}
		if !pngDropChunks[typ] {
			out = append(out, data[i:end]...)
		}
		i = end
		if typ == "IEND" {
			return out, nil
		}
	}
}

// WebP の付属情報の区画（EXIF・XMP）と、それを示す VP8X の旗。
const (
	webpVP8X     = "VP8X"
	webpFlagEXIF = 0x08
	webpFlagXMP  = 0x04
)

// stripWebP は EXIF と XMP の区画を外し、VP8X の旗を下ろして RIFF の大きさを直す。
// 残す区画は中身を変えない。RIFF の大きさより後ろの余りは落とす。
func stripWebP(data []byte) ([]byte, error) {
	bad := func(why string) error { return fmt.Errorf("%w: broken WebP (%s)", ErrNotAllowed, why) }
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return nil, bad("no RIFF/WEBP header")
	}
	riff := int(binary.LittleEndian.Uint32(data[4:8]))
	end := 8 + riff
	if riff < 4 || end > len(data) {
		return nil, bad("bad RIFF size")
	}
	out := make([]byte, 12, end)
	copy(out, data[:12])
	i := 12
	for i < end {
		if i+8 > end {
			return nil, bad("short chunk header")
		}
		id := string(data[i : i+4])
		size := int(binary.LittleEndian.Uint32(data[i+4 : i+8]))
		padded := size + size&1
		if size < 0 || i+8+size > end {
			return nil, bad("bad chunk size")
		}
		next := i + 8 + padded
		if next > end {
			next = end // 最後の区画の詰め物は無くてもよい
		}
		switch id {
		case "EXIF", "XMP ":
			// 付属情報は落とす
		case webpVP8X:
			if size < 1 {
				return nil, bad("short VP8X")
			}
			cp := append([]byte(nil), data[i:next]...)
			// VP8X の中身の先頭が旗のバイト（見出し 8 バイトの後ろ）
			cp[8] &^= webpFlagEXIF | webpFlagXMP
			out = append(out, cp...)
		default:
			out = append(out, data[i:next]...)
		}
		i = next
	}
	binary.LittleEndian.PutUint32(out[4:8], uint32(len(out)-8)) // #nosec G115 -- 添付の大きさの上限（数十 MB）より小さい
	return out, nil
}
