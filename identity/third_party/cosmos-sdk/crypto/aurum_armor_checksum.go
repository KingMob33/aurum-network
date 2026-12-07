// AURUM added: see VENDOR-MODIFICATIONS.md. Original upstream notices and license terms remain applicable.

package crypto

import (
	"encoding/base64"
	"strings"
)

// CRC24 preserves accidental corruption detection for the
// legacy Cosmos key export format. It is not authentication.
func legacyArmorCRC24(data []byte) uint32 {
	crc := uint32(0xB704CE)

	for _, b := range data {
		crc ^= uint32(b) << 16

		for i := 0; i < 8; i++ {
			crc <<= 1
			if crc&0x1000000 != 0 {
				crc ^= 0x1864CFB
			}
		}
	}

	return crc & 0xFFFFFF
}

func validLegacyArmorChecksum(
	input, blockType string, data []byte,
) bool {
	lines := strings.Split(
		strings.TrimSpace(input), "\n",
	)

	if len(lines) < 4 {
		return false
	}

	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}

	if lines[0] != "-----BEGIN "+blockType+"-----" {
		return false
	}

	if lines[len(lines)-1] != "-----END "+blockType+"-----" {
		return false
	}

	checksum := lines[len(lines)-2]

	if len(checksum) != 5 || checksum[0] != '=' {
		return false
	}

	for _, line := range lines[1 : len(lines)-2] {
		if strings.HasPrefix(line, "-----BEGIN ") ||
			strings.HasPrefix(line, "-----END ") ||
			strings.HasPrefix(line, "=") {
			return false
		}
	}

	decoded, err := base64.StdEncoding.Strict().
		DecodeString(checksum[1:])

	if err != nil || len(decoded) != 3 {
		return false
	}

	expected := uint32(decoded[0])<<16 |
		uint32(decoded[1])<<8 |
		uint32(decoded[2])

	return legacyArmorCRC24(data) == expected
}
