package app

import (
	"net"
	"testing"
)

// 内部・予約の宛先は拒み、外の宛先は通す（DNS の解決のあとに確かめる値）。
func TestPublicIP(t *testing.T) {
	deny := []string{"127.0.0.1", "10.1.2.3", "169.254.169.254", "172.16.0.1", "192.168.0.1", "100.64.0.1",
		"0.0.0.0", "224.0.0.1", "198.18.0.1", "240.0.0.1", "::1", "fc00::1", "fe80::1", "::", "ff02::1"}
	for _, s := range deny {
		if publicIP(net.ParseIP(s)) {
			t.Errorf("%s は拒むべき", s)
		}
	}
	for _, s := range []string{"8.8.8.8", "142.250.0.1", "2001:4860:4860::8888"} {
		if !publicIP(net.ParseIP(s)) {
			t.Errorf("%s は通すべき", s)
		}
	}
}

// ChatGPT の取得先は、許したホストの https だけ。ユーザー名・口番号・別のホストは拒む。
func TestCheckFileURL(t *testing.T) {
	hosts := []string{"files.example.test"}
	ok := []string{"https://files.example.test/a.pdf", "https://a.files.example.test/x"}
	for _, s := range ok {
		if _, err := checkFileURL(s, hosts); err != nil {
			t.Errorf("%s は通すべき: %v", s, err)
		}
	}
	bad := []string{"http://files.example.test/a.pdf", "https://user@files.example.test/a", "https://files.example.test:8443/a",
		"https://evil.test/a", "https://files.example.test.evil.test/a", "https://127.0.0.1/a", "ftp://files.example.test/a"}
	for _, s := range bad {
		if _, err := checkFileURL(s, hosts); err == nil {
			t.Errorf("%s は拒むべき", s)
		}
	}
	if _, err := checkFileURL("https://files.example.test/a.pdf", nil); err == nil {
		t.Error("取得先が空なら、どれも拒むべき")
	}
}
