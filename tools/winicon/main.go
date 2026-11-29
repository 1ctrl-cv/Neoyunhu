// Command winicon generates the Windows application icon resources for the
// Neoyunhu executables.
//
// It reads a square PNG (assets/icon.png by default), writes a multi-size ICO
// (assets/icon.ico) and three COFF object files with an .rsrc section:
//
//	rsrc_windows_386.syso
//	rsrc_windows_amd64.syso
//	rsrc_windows_arm64.syso
//
// The .syso files live in the repository root (the main package directory), so
// the Go linker automatically embeds the icon into every Windows build, no
// matter whether it is built by scripts/build.*, by CI or by a plain
// `GOOS=windows go build`. Non-Windows builds ignore them because of the
// _windows_GOARCH filename suffix.
//
// Regenerate after replacing assets/icon.png:
//
//	go generate ./...
//	# or: go run ./tools/winicon
//
// The COFF/.rsrc writer is derived from github.com/akavel/rsrc (MIT license,
// see internal/LICENSE-rsrc.txt).
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"neoyunhu/tools/winicon/internal/rsrc"
)

// iconSizes are the sizes written into the ICO. Windows Explorer / the taskbar
// pick the best match; 256 is stored as PNG, smaller sizes as 32-bit DIBs for
// maximum compatibility (including the Windows 7 compatible builds).
var iconSizes = []int{16, 24, 32, 48, 64, 128, 256}

func main() {
	root := repoRoot()
	pngPath := flag.String("png", filepath.Join(root, "assets", "icon.png"), "source square PNG")
	icoPath := flag.String("ico", filepath.Join(root, "assets", "icon.ico"), "generated multi-size ICO")
	outDir := flag.String("out", root, "directory for the rsrc_windows_*.syso files")
	archs := flag.String("archs", "386,amd64,arm64", "comma separated Windows architectures")
	flag.Parse()

	src, err := loadIconPNG(*pngPath)
	if err != nil {
		fatalf("%v", err)
	}
	if b := src.Bounds(); b.Dx() < 256 || b.Dy() < 256 {
		fmt.Fprintf(os.Stderr, "警告: %s 只有 %dx%d，建议至少 256x256（推荐 1024x1024）\n",
			*pngPath, b.Dx(), b.Dy())
	}

	icoData, err := buildICO(src)
	if err != nil {
		fatalf("生成 ICO 失败: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(*icoPath), 0o755); err != nil {
		fatalf("%v", err)
	}
	if err := os.WriteFile(*icoPath, icoData, 0o644); err != nil {
		fatalf("写入 %s 失败: %v", *icoPath, err)
	}
	fmt.Printf("已生成 %s（%d 个尺寸，%d 字节）\n", *icoPath, len(iconSizes), len(icoData))

	for _, arch := range strings.Split(*archs, ",") {
		arch = strings.TrimSpace(arch)
		if arch == "" {
			continue
		}
		out := filepath.Join(*outDir, "rsrc_windows_"+arch+".syso")
		if err := rsrc.Embed(out, arch, "", *icoPath); err != nil {
			fatalf("生成 %s 失败: %v", out, err)
		}
		info, err := os.Stat(out)
		if err != nil {
			fatalf("检查 %s 失败: %v", out, err)
		}
		fmt.Printf("已生成 %s（%d 字节）\n", out, info.Size())
	}
	fmt.Println("完成。Windows 构建会自动嵌入该图标，其它平台构建会忽略这些 .syso 文件。")
}

// repoRoot resolves the repository root from this source file, so the command
// works regardless of the current working directory.
func repoRoot() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "."
	}
	// <root>/tools/winicon/main.go
	return filepath.Dir(filepath.Dir(filepath.Dir(file)))
}

// loadIconPNG decodes the source image.
func loadIconPNG(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("打开图标源文件失败（请把方形 PNG 放在 %s）: %w", path, err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("解析 PNG 失败（必须是有效 PNG）: %w", err)
	}
	return img, nil
}

// buildICO converts the source image into a multi-size ICO.
func buildICO(src image.Image) ([]byte, error) {
	b := src.Bounds()
	side := b.Dx()
	if b.Dy() < side {
		side = b.Dy()
	}
	// Center crop to a square so non-square sources still look right.
	crop := image.Rect(
		b.Min.X+(b.Dx()-side)/2,
		b.Min.Y+(b.Dy()-side)/2,
		b.Min.X+(b.Dx()-side)/2+side,
		b.Min.Y+(b.Dy()-side)/2+side,
	)

	type entry struct {
		width, height int
		bitCount      int
		data          []byte
	}
	entries := make([]entry, 0, len(iconSizes))
	for _, size := range iconSizes {
		scaled := resizeCropped(src, crop, size)
		if size >= 256 {
			var buf bytes.Buffer
			if err := png.Encode(&buf, scaled); err != nil {
				return nil, fmt.Errorf("编码 %dx%d PNG 失败: %w", size, size, err)
			}
			entries = append(entries, entry{width: size, height: size, bitCount: 32, data: buf.Bytes()})
			continue
		}
		entries = append(entries, entry{width: size, height: size, bitCount: 32, data: encodeDIB(scaled)})
	}

	var out bytes.Buffer
	write := func(values ...any) {
		for _, value := range values {
			_ = binary.Write(&out, binary.LittleEndian, value)
		}
	}
	// ICONDIR
	write(uint16(0), uint16(1), uint16(len(entries)))
	offset := uint32(6 + 16*len(entries))
	for _, item := range entries {
		w, h := byte(item.width), byte(item.height)
		if item.width >= 256 {
			w, h = 0, 0
		}
		write(w, h, byte(0), byte(0), uint16(1), uint16(item.bitCount),
			uint32(len(item.data)), offset)
		offset += uint32(len(item.data))
	}
	for _, item := range entries {
		out.Write(item.data)
	}
	return out.Bytes(), nil
}

// resizeCropped box-filters crop into a size x size RGBA image. Averaging in
// premultiplied alpha keeps transparent edges from turning black.
func resizeCropped(src image.Image, crop image.Rectangle, size int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	sw, sh := crop.Dx(), crop.Dy()
	for y := 0; y < size; y++ {
		y0 := crop.Min.Y + y*sh/size
		y1 := crop.Min.Y + (y+1)*sh/size
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < size; x++ {
			x0 := crop.Min.X + x*sw/size
			x1 := crop.Min.X + (x+1)*sw/size
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var sumR, sumG, sumB, sumA, count uint64
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					r, g, b, a := src.At(xx, yy).RGBA() // 16-bit alpha-premultiplied values
					sumR += uint64(r)
					sumG += uint64(g)
					sumB += uint64(b)
					sumA += uint64(a)
					count++
				}
			}
			if count == 0 || sumA == 0 {
				continue
			}
			// RGBA() returns alpha-premultiplied 16-bit channels. Convert back to
			// straight alpha: channel = premultipliedSUM / alphaSUM (both sums are
			// over the same number of source pixels, so the count cancels out).
			straight := func(sum uint64) byte {
				return byte(sum * 255 / sumA)
			}
			alpha := sumA * 255 / (count * 0xffff)
			if alpha == 0 {
				continue
			}
			dst.SetNRGBA(x, y, color.NRGBA{
				R: straight(sumR),
				G: straight(sumG),
				B: straight(sumB),
				A: byte(alpha),
			})
		}
	}
	return dst
}

// encodeDIB encodes one ICO image as a 32-bit BMP (BITMAPINFOHEADER + bottom-up
// BGRA pixels + 1-bit AND mask), the classic format every Windows version reads.
func encodeDIB(img *image.NRGBA) []byte {
	size := img.Bounds().Dx()
	maskRowBytes := ((size + 31) / 32) * 4
	pixelBytes := size * size * 4
	maskBytes := maskRowBytes * size
	data := make([]byte, 40+pixelBytes+maskBytes)
	le := binary.LittleEndian

	le.PutUint32(data[0:], 40)                  // biSize
	le.PutUint32(data[4:], uint32(size))        // biWidth
	le.PutUint32(data[8:], uint32(size*2))      // biHeight (XOR + AND)
	le.PutUint16(data[12:], 1)                  // biPlanes
	le.PutUint16(data[14:], 32)                 // biBitCount
	le.PutUint32(data[16:], 0)                  // biCompression = BI_RGB
	le.PutUint32(data[20:], uint32(pixelBytes)) // biSizeImage

	pos := 40
	for y := size - 1; y >= 0; y-- { // bottom-up
		for x := 0; x < size; x++ {
			c := img.NRGBAAt(x, y)
			data[pos] = c.B
			data[pos+1] = c.G
			data[pos+2] = c.R
			data[pos+3] = c.A
			pos += 4
		}
	}
	// AND mask: alpha is handled by the 32-bit pixels, so the mask stays 0.
	return data
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
