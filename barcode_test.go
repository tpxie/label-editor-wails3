package main

import "testing"

func TestEncodeBarcodes(t *testing.T) {
	cases := []struct {
		name    string
		obj     map[string]any
		content string
		wantN   int
		isQR    bool
	}{
		{"qr", map[string]any{"type": "qr", "ecc": "M"}, "https://example.com/abc", 0, true},
		{"code128", map[string]any{"type": "barcode", "symbology": "code128"}, "ABC-1234", 0, false},
		{"code39", map[string]any{"type": "barcode", "symbology": "code39"}, "ABC-123", 0, false},
		{"code93", map[string]any{"type": "barcode", "symbology": "code93"}, "ABC-123", 0, false},
		{"ean13", map[string]any{"type": "barcode", "symbology": "ean13"}, "690123456789", 95, false},
		{"ean8", map[string]any{"type": "barcode", "symbology": "ean8"}, "9638507", 67, false},
		{"upca", map[string]any{"type": "barcode", "symbology": "upca"}, "03600029145", 95, false},
		{"upce", map[string]any{"type": "barcode", "symbology": "upce"}, "0123456", 51, false},
		{"itf", map[string]any{"type": "barcode", "symbology": "interleaved2of5"}, "1234567890", 0, false},
		{"itf14", map[string]any{"type": "barcode", "symbology": "itf14"}, "1234567890123", 0, false},
		{"codabar", map[string]any{"type": "barcode", "symbology": "rationalizedCodabar"}, "A123456A", 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			enc, err := encodeBarcode(tc.obj, tc.content)
			if err != nil {
				t.Fatalf("encode failed: %v", err)
			}
			if enc.IsQR != tc.isQR {
				t.Fatalf("isQR = %v, want %v", enc.IsQR, tc.isQR)
			}
			if tc.wantN > 0 && enc.N != tc.wantN {
				t.Fatalf("modules = %d, want %d", enc.N, tc.wantN)
			}
			if enc.N <= 0 || len(enc.Modules) == 0 {
				t.Fatalf("empty encoding")
			}
			if tc.isQR && len(enc.Modules) != enc.N*enc.N {
				t.Fatalf("qr matrix size mismatch")
			}
			if !tc.isQR && len(enc.Modules) != enc.N {
				t.Fatalf("1d module count mismatch: %d vs %d", len(enc.Modules), enc.N)
			}
		})
	}
	if _, err := encodeBarcode(map[string]any{"type": "barcode", "symbology": "ean13"}, "123"); err == nil {
		t.Fatal("expected error for invalid EAN-13")
	}
	if _, err := encodeBarcode(map[string]any{"type": "barcode", "symbology": "code128"}, ""); err == nil {
		t.Fatal("expected error for empty barcode")
	}
}

func TestUPCEKnown(t *testing.T) {
	bits, display, err := encodeUPCE("0425261") // UPC-E 0425261 -> UPC-A 042100005264? actually canonical sample
	if err != nil {
		t.Fatalf("upce encode failed: %v", err)
	}
	if len(bits) != 51 {
		t.Fatalf("upce length = %d, want 51", len(bits))
	}
	if display == "" {
		t.Fatalf("empty display")
	}
}
