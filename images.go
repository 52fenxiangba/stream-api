package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	qr "github.com/skip2/go-qrcode"
	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
	"image/jpeg"
	"image/png"
	"strconv"
	"strings"
)

var imageSlots = make(chan struct{}, 3)

func picture(id, q string, raw []byte) (any, int) {
	select {
	case imageSlots <- struct{}{}:
		defer func() { <-imageSlots }()
	default:
		return "图片处理繁忙", 429
	}
	if id == "qr" {
		if s, e := qr.Encode(q, qr.Medium, 512); e == nil && q != "" {
			return "data:image/png;base64," + base64.StdEncoding.EncodeToString(s), 200
		}
		return "二维码内容为空或过长", 400
	}
	c, _, e := image.DecodeConfig(bytes.NewReader(raw))
	if e != nil || c.Width <= 0 || c.Height <= 0 || c.Width > 6000 || c.Height > 6000 || c.Width*c.Height > 4000000 {
		return "请上传不超过 4 百万像素的 PNG 或 JPEG", 400
	}
	im, _, e := image.Decode(bytes.NewReader(raw))
	if e != nil {
		return "图片损坏", 400
	}
	n, _ := strconv.Atoi(q)
	kind := "png"
	quality := 90
	switch id {
	case "imginfo":
		return map[string]int{"width": c.Width, "height": c.Height, "pixels": c.Width * c.Height}, 200
	case "rotate90", "rotate180", "flipx", "flipy", "grayscale", "negative", "square":
		im = transformImage(id, im)
	case "scan":
		bitmap, e := gozxing.NewBinaryBitmapFromImage(im)
		if e == nil {
			r, e := qrcode.NewQRCodeReader().Decode(bitmap, nil)
			if e == nil {
				return r.GetText(), 200
			}
		}
		return "未识别到二维码", 400
	case "compress":
		if n < 1 || n > 95 {
			return "质量范围 1–95", 400
		}
		quality = n
		kind = "jpeg"
	case "convert":
		if q == "jpg" {
			kind = "jpeg"
		} else if q != "png" {
			return "格式应为 jpg 或 png", 400
		}
	case "portrait":
		size := min(c.Width, c.Height)
		x, y := (c.Width-size)/2, (c.Height-size)/2
		d := image.NewRGBA(image.Rect(0, 0, 96, 96))
		draw.BiLinear.Scale(d, d.Bounds(), im, image.Rect(x, y, x+size, y+size), draw.Src, nil)
		im = d
	case "resize":
		if n < 1 || n > 2048 {
			return "目标尺寸超限", 400
		}
		h := max(1, n*c.Height/c.Width)
		if h > 4096 || n*h > 4000000 {
			return "目标尺寸超限", 400
		}
		d := image.NewRGBA(image.Rect(0, 0, n, h))
		draw.BiLinear.Scale(d, d.Bounds(), im, im.Bounds(), draw.Src, nil)
		im = d
	case "watermark":
		if q == "" || len(q) > 64 || len(q)*7+12 > c.Width || c.Height < 24 || strings.IndexFunc(q, func(r rune) bool { return r < 32 || r > 126 }) != -1 {
			return "请输入图片可容纳的英文水印", 400
		}
		d := image.NewRGBA(im.Bounds())
		draw.Draw(d, d.Bounds(), im, image.Point{}, draw.Src)
		f := font.Drawer{Dst: d, Src: image.Black, Face: basicfont.Face7x13, Dot: fixed.P(7, c.Height-5)}
		f.DrawString(q)
		f.Src = image.White
		f.Dot = fixed.P(6, c.Height-6)
		f.DrawString(q)
		im = d
	case "color":
		counts := map[uint32]int{}
		var best uint32
		for y := 0; y < c.Height; y++ {
			for x := 0; x < c.Width; x++ {
				px := color.NRGBAModel.Convert(im.At(x, y)).(color.NRGBA)
				if px.A < 128 {
					continue
				}
				k := uint32(px.R>>4)*0x110000 + uint32(px.G>>4)*0x1100 + uint32(px.B>>4)*17
				counts[k]++
				if counts[k] > counts[best] {
					best = k
				}
			}
		}
		if len(counts) == 0 {
			return "图片完全透明", 400
		}
		return fmt.Sprintf("#%06X", best), 200
	}
	var buf bytes.Buffer
	if kind == "png" {
		e = png.Encode(&buf, im)
	} else {
		e = jpeg.Encode(&buf, im, &jpeg.Options{Quality: quality})
	}
	if e != nil {
		return "编码失败", 500
	}
	return "data:image/" + kind + ";base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), 200
}
