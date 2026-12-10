package main

import (
	"strings"
	"testing"
)

func TestValidateCredentials(t *testing.T) {
	jwt := strings.Repeat("j", 32)
	admin := strings.Repeat("a", 32)
	operator := strings.Repeat("o", 32)
	keys, err := validateCredentials(jwt, admin, "operator="+operator)
	if err != nil || len(keys) != 1 || keys[0].Actor != "operator" {
		t.Fatalf("valid config rejected: %v", err)
	}
	for _, bad := range []struct{ jwt, admin, operator string }{
		{"short", admin, ""},
		{jwt, "short", ""},
		{jwt, jwt, ""},
		{jwt, admin, "operator=" + admin},
		{jwt, admin, "bad name=" + operator},
		{jwt, "change-me-to-a-long-random-string", ""},
	} {
		if _, err := validateCredentials(bad.jwt, bad.admin, bad.operator); err == nil {
			t.Fatal("unsafe credentials accepted")
		}
	}
}
