package main

import (
	"encoding/base64"
	"errors"
	"image/png"
	neturl "net/url"
	"strings"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
)

func loginConfirmURL(encoded string) (string, error) {
	img, err := png.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded)))
	if err != nil {
		return "", err
	}
	bitmap, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return "", err
	}
	result, err := qrcode.NewQRCodeReader().DecodeWithoutHints(bitmap)
	if err != nil {
		return "", err
	}
	u, err := neturl.Parse(result.GetText())
	if err != nil || u.Scheme != "https" || u.Host != "weread.qq.com" || u.User != nil || u.EscapedPath() != "/web/confirm" || u.Fragment != "" {
		return "", errors.New("非微信读书登录确认地址")
	}
	params, err := neturl.ParseQuery(u.RawQuery)
	if err != nil || len(params) != 1 || len(params["uid"]) != 1 || strings.TrimSpace(params.Get("uid")) == "" {
		return "", errors.New("无效的微信读书登录参数")
	}
	return u.String(), nil
}
