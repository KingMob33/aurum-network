package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"io"

	"golang.org/x/crypto/scrypt"
)

const recoveryMagic = "AURUM-CHAT-RECOVERY-V1\n"

const (
	recoverySaltSize = 32
	recoveryKeySize  = 32
	recoveryMaxPlain = 8192
	recoveryOverhead = 28
	recoveryN        = 1 << 17
	recoveryR        = 8
	recoveryP        = 1
)

func validateRecoveryPassword(password []byte) error {
	if len(password) < 16 || len(password) > 1024 {
		return errors.New("password must contain 16 to 1024 bytes")
	}
	return nil
}

func recoveryCipher(password, salt []byte) (cipher.AEAD, error) {
	if err := validateRecoveryPassword(password); err != nil {
		return nil, err
	}

	if len(salt) != recoverySaltSize {
		return nil, errors.New("invalid recovery salt")
	}

	key, err := scrypt.Key(
		password,
		salt,
		recoveryN,
		recoveryR,
		recoveryP,
		recoveryKeySize,
	)

	if err != nil {
		return nil, err
	}

	defer wipePeerBytes(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	return cipher.NewGCMWithRandomNonce(block)
}

func encryptPeerRecovery(raw, password []byte) ([]byte, error) {
	if len(raw) == 0 || len(raw) > recoveryMaxPlain {
		return nil, errors.New("invalid recovery payload")
	}

	if err := validateRecoveryPassword(password); err != nil {
		return nil, err
	}

	salt := make([]byte, recoverySaltSize)

	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, err
	}

	header := append([]byte(recoveryMagic), salt...)

	aead, err := recoveryCipher(password, salt)
	if err != nil {
		return nil, err
	}

	encrypted := aead.Seal(nil, nil, raw, header)

	return append(header, encrypted...), nil
}

func decryptPeerRecovery(data, password []byte) ([]byte, error) {
	headerSize := len(recoveryMagic) + recoverySaltSize

	if len(data) < headerSize+recoveryOverhead+1 ||
		len(data) > headerSize+recoveryOverhead+recoveryMaxPlain {
		return nil, errors.New("invalid recovery file size")
	}

	if !bytes.HasPrefix(data, []byte(recoveryMagic)) {
		return nil, errors.New("unsupported recovery format")
	}

	if err := validateRecoveryPassword(password); err != nil {
		return nil, err
	}

	header := data[:headerSize]
	salt := header[len(recoveryMagic):]

	aead, err := recoveryCipher(password, salt)
	if err != nil {
		return nil, err
	}

	raw, err := aead.Open(
		nil,
		nil,
		data[headerSize:],
		header,
	)

	if err != nil {
		return nil, errors.New(
			"incorrect password or damaged recovery file",
		)
	}

	if len(raw) == 0 || len(raw) > recoveryMaxPlain {
		wipePeerBytes(raw)
		return nil, errors.New("invalid recovered payload")
	}

	return raw, nil
}
