package handler

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/auth/domain"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/facility/service"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/jwt"
)

// Builds a minimal PNG IHDR claiming huge dimensions (decompression bomb)
// without allocating any pixel data.
func fakeGiantPNGHeader(width, height uint32) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	var ihdr bytes.Buffer
	ihdr.WriteString("IHDR")
	_ = binary.Write(&ihdr, binary.BigEndian, width)
	_ = binary.Write(&ihdr, binary.BigEndian, height)
	ihdr.Write([]byte{8, 2, 0, 0, 0}) // 8-bit RGB
	_ = binary.Write(&buf, binary.BigEndian, uint32(13))
	buf.Write(ihdr.Bytes())
	_ = binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(ihdr.Bytes()))
	return buf.Bytes()
}

func TestCompressImage_RejectsDecompressionBombBeforeDecode(t *testing.T) {
	bomb := fakeGiantPNGHeader(50000, 50000)
	_, _, _, ok, err := compressImage(bytes.NewReader(bomb))
	if err == nil || ok {
		t.Fatalf("expected huge PNG dimensions to be rejected before decoding, got ok=%v err=%v", ok, err)
	}
}

func TestCreateFacility_RejectsXSSImageURLAndAllowsSuperAdminGuard(t *testing.T) {
	signer, err := jwt.NewSigner("Zzzzz7xT2sQf6bR8mZ0nY5cJ1hW4eD2xPqRsNmLkJhGfEdCbA9Z8Y7W6V5U4T3", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	h := New(nil, signer, nil)
	mux := http.NewServeMux()
	h.Register(mux)

	superTok, _ := signer.Generate("super@example.com", "1", domain.RoleSuperAdmin)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/facilities", strings.NewReader(`{
		"name": "Royal Hall",
		"type": "HALL",
		"imageUrls": ["javascript:alert(1)"]
	}`))
	req.Header.Set("Authorization", "Bearer "+superTok)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	// Reaches validation (not 403) and rejects javascript: URL with 400
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for javascript: image URL with SUPER_ADMIN token, got %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestCompareService_RejectsCaseInsensitiveDuplicateAndNaNCoords(t *testing.T) {
	svc := service.NewCompareService(nil)
	_, err := svc.Compare(t.Context(), service.CompareRequest{
		Type:     "hotel",
		VenueIDs: []string{"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "AAAAAAAA-AAAA-AAAA-AAAA-AAAAAAAAAAAA"},
	})
	if err == nil {
		t.Fatal("expected case-insensitive duplicate UUIDs to fail")
	}

	nanVal := math.NaN()
	_, err = svc.Compare(t.Context(), service.CompareRequest{
		Type:     "hotel",
		VenueIDs: []string{"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"},
		UserLat:  &nanVal,
	})
	if err == nil {
		t.Fatal("expected NaN coordinate to fail validation")
	}
}
