// AURUM added: see VENDOR-MODIFICATIONS.md. Original upstream notices and license terms remain applicable.

package crypto

import (
	"strings"
	"testing"
)

func TestAurumLegacyArmorChecksum(t *testing.T) {
	if legacyArmorCRC24([]byte("123456789")) != 0x21CF02 {
		t.Fatal("CRC24 reference vector failed")
	}

	original := EncodeArmor(
		"TENDERMINT KEY INFO",
		nil,
		[]byte("123456789"),
	)

	lines := strings.Split(
		strings.TrimSpace(original), "\n",
	)

	checksumIndex := len(lines) - 2

	if !strings.HasPrefix(lines[checksumIndex], "=") {
		t.Fatal("checksum missing")
	}

	if _, _, data, err := DecodeArmor(original); err != nil ||
		string(data) != "123456789" {
		t.Fatal("valid armor rejected", err)
	}

	if _, _, _, err := DecodeArmor(
		strings.ReplaceAll(original, "\n", "\r\n"),
	); err != nil {
		t.Fatal("CRLF armor rejected", err)
	}

	bad := append([]string(nil), lines...)
	bad[checksumIndex] = "=AAAA"

	if _, _, _, err := DecodeArmor(
		strings.Join(bad, "\n"),
	); err == nil {
		t.Fatal("corrupted checksum accepted")
	}

	missing := append([]string(nil), lines[:checksumIndex]...)
	missing = append(missing, lines[len(lines)-1])

	if _, _, _, err := DecodeArmor(
		strings.Join(missing, "\n"),
	); err == nil {
		t.Fatal("missing checksum accepted")
	}

	t.Log("LEGACY ARMOR CHECKSUM: PASS")
}
