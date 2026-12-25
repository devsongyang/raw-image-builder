package qemuboot

import (
	"bufio"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"strconv"
	"strings"
)

func ConvertPPMToPNG(ppmPath, pngPath string) error {
	f, err := os.Open(ppmPath)
	if err != nil {
		return err
	}
	defer f.Close()
	img, err := decodePPM(f)
	if err != nil {
		return err
	}
	out, err := os.Create(pngPath)
	if err != nil {
		return err
	}
	defer out.Close()
	return png.Encode(out, img)
}

func decodePPM(r io.Reader) (image.Image, error) {
	br := bufio.NewReader(r)
	magic, err := readToken(br)
	if err != nil {
		return nil, err
	}
	if magic != "P6" {
		return nil, fmt.Errorf("unsupported PPM magic %q", magic)
	}
	wTok, err := readToken(br)
	if err != nil {
		return nil, err
	}
	hTok, err := readToken(br)
	if err != nil {
		return nil, err
	}
	maxTok, err := readToken(br)
	if err != nil {
		return nil, err
	}
	w, err := strconv.Atoi(wTok)
	if err != nil {
		return nil, err
	}
	h, err := strconv.Atoi(hTok)
	if err != nil {
		return nil, err
	}
	maxv, err := strconv.Atoi(maxTok)
	if err != nil {
		return nil, err
	}
	if maxv != 255 {
		return nil, fmt.Errorf("unsupported PPM maxval %d", maxv)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	buf := make([]byte, 3)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if _, err := io.ReadFull(br, buf); err != nil {
				return nil, err
			}
			i := img.PixOffset(x, y)
			img.Pix[i+0] = buf[0]
			img.Pix[i+1] = buf[1]
			img.Pix[i+2] = buf[2]
			img.Pix[i+3] = 255
		}
	}
	return img, nil
}

func readToken(br *bufio.Reader) (string, error) {
	for {
		b, err := br.ReadByte()
		if err != nil {
			return "", err
		}
		if b == '#' {
			if _, err := br.ReadString('\n'); err != nil {
				return "", err
			}
			continue
		}
		if b == ' ' || b == '\n' || b == '\r' || b == '\t' {
			continue
		}
		var sb strings.Builder
		sb.WriteByte(b)
		for {
			c, err := br.ReadByte()
			if err != nil {
				return sb.String(), nil
			}
			if c == ' ' || c == '\n' || c == '\r' || c == '\t' {
				return sb.String(), nil
			}
			sb.WriteByte(c)
		}
	}
}

func WritePlaceholderPNG(path, title string, r, g, b uint8) error {
	img := image.NewRGBA(image.Rect(0, 0, 640, 360))
	for y := 0; y < 360; y++ {
		for x := 0; x < 640; x++ {
			i := img.PixOffset(x, y)
			img.Pix[i+0] = r
			img.Pix[i+1] = g
			img.Pix[i+2] = b
			img.Pix[i+3] = 255
			if y < 36 || y > 324 || x < 8 || x > 632 {
				img.Pix[i+0] = 20
				img.Pix[i+1] = 28
				img.Pix[i+2] = 48
			}
		}
	}
	_ = title
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}
