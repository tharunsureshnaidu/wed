package handler

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png" // registers the PNG decoder for image.Decode
	"io"
)

const (
	maxImageDimension       = 1920
	maxSourceImageDimension = 10000
	maxSourcePixels         = 40_000_000
	jpegQuality             = 82
)

// compressImage validates dimensions before full pixel allocation (preventing
// decompression bombs), normalizes EXIF orientation so portrait photos stay
// upright, scales down above 1920px, and re-encodes as JPEG.
func compressImage(rs io.ReadSeeker) (out []byte, contentType, ext string, ok bool, err error) {
	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		return nil, "", "", false, nil
	}
	orientation := readJPEGOrientation(rs)
	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		return nil, "", "", false, nil
	}
	cfg, format, cfgErr := image.DecodeConfig(rs)
	if cfgErr != nil {
		_, _ = rs.Seek(0, io.SeekStart)
		return nil, "", "", false, nil
	}
	if cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > maxSourceImageDimension || cfg.Height > maxSourceImageDimension ||
		int64(cfg.Width)*int64(cfg.Height) > maxSourcePixels {
		return nil, "", "", false, fmt.Errorf("image dimensions %dx%d exceed safe limits", cfg.Width, cfg.Height)
	}
	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		return nil, "", "", false, nil
	}
	src, _, decErr := image.Decode(rs)
	if decErr != nil {
		return nil, "", "", false, nil
	}
	if format == "jpeg" && orientation >= 2 && orientation <= 8 {
		src = applyOrientation(src, orientation)
	}

	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > maxImageDimension || h > maxImageDimension {
		src = scaleDown(src, w, h)
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, flatten(src), &jpeg.Options{Quality: jpegQuality}); err != nil {
		return nil, "", "", false, nil
	}
	return buf.Bytes(), "image/jpeg", ".jpg", true, nil
}

// readJPEGOrientation extracts the EXIF Orientation tag (1..8) from a JPEG's
// APP1 header without third-party dependencies. Returns 1 when absent/unreadable.
func readJPEGOrientation(r io.Reader) int {
	head := make([]byte, 65536)
	n, _ := io.ReadFull(r, head)
	data := head[:n]
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	pos := 2
	for pos+4 <= len(data) {
		if data[pos] != 0xFF {
			return 1
		}
		marker := data[pos+1]
		if marker == 0xDA || marker == 0xD9 {
			return 1
		}
		if marker == 0x00 || (marker >= 0xD0 && marker <= 0xD7) {
			pos += 2
			continue
		}
		segLen := int(binary.BigEndian.Uint16(data[pos+2 : pos+4]))
		if segLen < 2 || pos+2+segLen > len(data) {
			return 1
		}
		if marker == 0xE1 && segLen >= 14 && string(data[pos+4:pos+10]) == "Exif\x00\x00" {
			tiff := data[pos+10 : pos+2+segLen]
			if len(tiff) < 8 {
				return 1
			}
			var bo binary.ByteOrder
			if string(tiff[0:2]) == "II" {
				bo = binary.LittleEndian
			} else if string(tiff[0:2]) == "MM" {
				bo = binary.BigEndian
			} else {
				return 1
			}
			ifdOff := int(bo.Uint32(tiff[4:8]))
			if ifdOff < 8 || ifdOff+2 > len(tiff) {
				return 1
			}
			entries := int(bo.Uint16(tiff[ifdOff : ifdOff+2]))
			for i := 0; i < entries; i++ {
				off := ifdOff + 2 + i*12
				if off+12 > len(tiff) {
					break
				}
				if bo.Uint16(tiff[off:off+2]) == 0x0112 {
					return int(bo.Uint16(tiff[off+8 : off+10]))
				}
			}
			return 1
		}
		pos += 2 + segLen
	}
	return 1
}

func applyOrientation(src image.Image, orient int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	outW, outH := w, h
	if orient >= 5 && orient <= 8 {
		outW, outH = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, outW, outH))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var nx, ny int
			switch orient {
			case 2:
				nx, ny = w-1-x, y
			case 3:
				nx, ny = w-1-x, h-1-y
			case 4:
				nx, ny = x, h-1-y
			case 5:
				nx, ny = y, x
			case 6:
				nx, ny = h-1-y, x
			case 7:
				nx, ny = h-1-y, w-1-x
			case 8:
				nx, ny = y, w-1-x
			default:
				nx, ny = x, y
			}
			dst.Set(nx, ny, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

// scaleDown does a box-average resample. Nearest-neighbour is one line shorter
// but aliases badly on photographs, which is the entire input here.
//
// ponytail: hand-rolled rather than pulling in golang.org/x/image/draw for one
// call. Swap in draw.CatmullRom if the quality ever matters more than the
// dependency.
func scaleDown(src image.Image, w, h int) image.Image {
	scale := float64(maxImageDimension) / float64(max(w, h))
	nw, nh := int(float64(w)*scale), int(float64(h)*scale)
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}

	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	bx, by := float64(w)/float64(nw), float64(h)/float64(nh)
	b := src.Bounds()
	for y := 0; y < nh; y++ {
		for x := 0; x < nw; x++ {
			// Average the source box this destination pixel covers.
			x0, y0 := int(float64(x)*bx), int(float64(y)*by)
			x1, y1 := int(float64(x+1)*bx), int(float64(y+1)*by)
			if x1 <= x0 {
				x1 = x0 + 1
			}
			if y1 <= y0 {
				y1 = y0 + 1
			}
			var rs, gs, bs, as, n uint64
			for sy := y0; sy < y1 && sy < b.Dy(); sy++ {
				for sx := x0; sx < x1 && sx < b.Dx(); sx++ {
					r, g, bl, a := src.At(b.Min.X+sx, b.Min.Y+sy).RGBA()
					rs += uint64(r)
					gs += uint64(g)
					bs += uint64(bl)
					as += uint64(a)
					n++
				}
			}
			if n == 0 {
				continue
			}
			i := dst.PixOffset(x, y)
			dst.Pix[i+0] = uint8(rs / n >> 8)
			dst.Pix[i+1] = uint8(gs / n >> 8)
			dst.Pix[i+2] = uint8(bs / n >> 8)
			dst.Pix[i+3] = uint8(as / n >> 8)
		}
	}
	return dst
}

// flatten composites onto white. JPEG has no alpha channel, so a transparent
// PNG would otherwise encode its transparent areas as black.
func flatten(src image.Image) image.Image {
	b := src.Bounds()
	dst := image.NewRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, a := src.At(x, y).RGBA()
			// Source-over white: c*alpha + 255*(1-alpha), in 16-bit space.
			inv := 0xffff - a
			i := dst.PixOffset(x, y)
			dst.Pix[i+0] = uint8((r + inv) >> 8)
			dst.Pix[i+1] = uint8((g + inv) >> 8)
			dst.Pix[i+2] = uint8((bl + inv) >> 8)
			dst.Pix[i+3] = 0xff
		}
	}
	return dst
}
