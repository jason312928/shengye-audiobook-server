package security

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/text/unicode/norm"
)

var unsafeName = regexp.MustCompile(`[^\pL\pN_.()\-]+`)

func SanitizeFilename(name, fallback string) string {
	name = strings.ReplaceAll(norm.NFKC.String(filepath.Base(strings.ReplaceAll(name, "\x00", ""))), "\\", "_")
	ext := strings.ToLower(filepath.Ext(name))
	if len(ext) > 10 {
		ext = ext[:10]
	}
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	stem = strings.Trim(unsafeName.ReplaceAllString(strings.TrimSpace(stem), "_"), "._")
	if len([]rune(stem)) > 100 {
		stem = string([]rune(stem)[:100])
	}
	if stem == "" {
		stem = fallback
	}
	return stem + ext
}

func EnsureWithin(root, candidate string) (string, error) {
	r, e := filepath.Abs(root)
	if e != nil {
		return "", e
	}
	c, e := filepath.Abs(candidate)
	if e != nil {
		return "", e
	}
	rel, e := filepath.Rel(r, c)
	if e != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("检测到非法路径")
	}
	return c, nil
}

func ValidateUpload(raw []byte, original string, maxBytes int64, maxFiles int, maxUnpacked int64) (string, error) {
	if len(raw) == 0 {
		return "", fmt.Errorf("文件为空")
	}
	if int64(len(raw)) > maxBytes {
		return "", fmt.Errorf("文件超过上传大小限制")
	}
	switch strings.ToLower(filepath.Ext(original)) {
	case ".txt":
		if bytes.Contains(first(raw, 4096), []byte{0}) && !(bytes.HasPrefix(raw, []byte{0xff, 0xfe}) || bytes.HasPrefix(raw, []byte{0xfe, 0xff})) {
			return "", fmt.Errorf("TXT 包含异常二进制内容")
		}
		return "txt", nil
	case ".epub":
		if err := ValidateEPUB(raw, maxFiles, maxUnpacked); err != nil {
			return "", err
		}
		return "epub", nil
	default:
		return "", fmt.Errorf("仅支持 TXT 和 EPUB")
	}
}

func ValidateEPUB(raw []byte, maxFiles int, maxUnpacked int64) error {
	zr, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if e != nil {
		return fmt.Errorf("EPUB 不是有效的 ZIP 容器")
	}
	if len(zr.File) > maxFiles {
		return fmt.Errorf("EPUB 文件数量超过限制（%d）", maxFiles)
	}
	var total uint64
	mimeOK := false
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		clean := path.Clean(name)
		if strings.HasPrefix(name, "/") || clean == ".." || strings.HasPrefix(clean, "../") {
			return fmt.Errorf("EPUB 包含路径穿越条目")
		}
		if f.UncompressedSize64 > 256*1024*1024 {
			return fmt.Errorf("EPUB 包含异常大的单文件")
		}
		total += f.UncompressedSize64
		if total > uint64(maxUnpacked) {
			return fmt.Errorf("EPUB 展开体积超过限制")
		}
		if f.CompressedSize64 > 0 && f.UncompressedSize64/f.CompressedSize64 > 500 {
			return fmt.Errorf("EPUB 包含疑似压缩炸弹条目")
		}
		if name == "mimetype" {
			r, err := f.Open()
			if err == nil {
				b, _ := io.ReadAll(io.LimitReader(r, 100))
				r.Close()
				mimeOK = string(bytes.TrimSpace(b)) == "application/epub+zip"
			}
		}
	}
	if !mimeOK {
		return fmt.Errorf("EPUB mimetype 不正确")
	}
	return nil
}

func SHA256(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }
func first(b []byte, n int) []byte {
	if len(b) > n {
		return b[:n]
	}
	return b
}
