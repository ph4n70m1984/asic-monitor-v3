package vpn

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"strings"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
)

type ManualVPNInput struct {
	PrivateKey   string `json:"private_key"`
	Address      string `json:"address"`
	PublicKey    string `json:"public_key"`
	PresharedKey string `json:"preshared_key"`
	Endpoint     string `json:"endpoint"`
	AllowedIPs   string `json:"allowed_ips"`
	Keepalive    int    `json:"keepalive"`
}

func BuildConfigFromManual(in ManualVPNInput) string {
	ka := in.Keepalive
	if ka <= 0 {
		ka = 25
	}
	allowed := strings.TrimSpace(in.AllowedIPs)
	if allowed == "" {
		allowed = "0.0.0.0/0"
	}

	var b strings.Builder
	b.WriteString("[Interface]\n")
	fmt.Fprintf(&b, "PrivateKey = %s\n", strings.TrimSpace(in.PrivateKey))
	fmt.Fprintf(&b, "Address = %s\n\n", strings.TrimSpace(in.Address))
	b.WriteString("[Peer]\n")
	fmt.Fprintf(&b, "PublicKey = %s\n", strings.TrimSpace(in.PublicKey))
	if strings.TrimSpace(in.PresharedKey) != "" {
		fmt.Fprintf(&b, "PresharedKey = %s\n", strings.TrimSpace(in.PresharedKey))
	}
	fmt.Fprintf(&b, "Endpoint = %s\n", strings.TrimSpace(in.Endpoint))
	fmt.Fprintf(&b, "AllowedIPs = %s\n", allowed)
	fmt.Fprintf(&b, "PersistentKeepalive = %d\n", ka)
	return b.String()
}

func DecodeQRFromBase64(dataURL string) (string, error) {
	if idx := strings.Index(dataURL, ","); idx != -1 {
		dataURL = dataURL[idx+1:]
	}

	rawBytes, err := base64.StdEncoding.DecodeString(dataURL)
	if err != nil {
		return "", fmt.Errorf("ошибка декодирования изображения: %w", err)
	}

	img, _, err := image.Decode(bytes.NewReader(rawBytes))
	if err != nil {
		return "", fmt.Errorf("поддерживаются только PNG и JPEG: %w", err)
	}

	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return "", fmt.Errorf("ошибка обработки картинки: %w", err)
	}

	reader := qrcode.NewQRCodeReader()
	res, err := reader.Decode(bmp, nil)
	if err != nil {
		return "", fmt.Errorf("QR-код не обнаружен на изображении")
	}

	cfgText := res.GetText()
	if _, err := ParseWgConfig(cfgText); err != nil {
		return "", fmt.Errorf("QR-код не содержит валидный конфиг WireGuard: %w", err)
	}
	return cfgText, nil
}