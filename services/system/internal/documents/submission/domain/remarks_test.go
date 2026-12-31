package domain

import "testing"

// 再提出の規則: 未解決の指摘が一つでも残れば拒否する（判定は CheckRemarksResolved に一か所）
func TestCheckRemarksResolved(t *testing.T) {
	if err := CheckRemarksResolved(0); err != nil {
		t.Fatalf("no open remarks: want nil, got %v", err)
	}
	if err := CheckRemarksResolved(1); err != ErrOpenRemarks {
		t.Fatalf("one open remark: want ErrOpenRemarks, got %v", err)
	}
}
