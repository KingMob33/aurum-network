package main

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

const peerKeyMagic = "AURUM-P2P-DPAPI-V1\n"

func wipePeerBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

func readPeerKey(path string, legacy bool) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	b, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil {
		wipePeerBytes(b)
		return nil, err
	}

	if len(b) == 0 || len(b) > 65536 {
		wipePeerBytes(b)
		return nil, fmt.Errorf("invalid peer key size")
	}

	protected := bytes.HasPrefix(b, []byte(peerKeyMagic))

	if legacy {
		if protected {
			wipePeerBytes(b)
			return nil, fmt.Errorf("key already protected")
		}
		return b, nil
	}

	defer wipePeerBytes(b)

	if !protected {
		return nil, fmt.Errorf("legacy key requires explicit DPAPI migration")
	}

	return dpapi(b[len(peerKeyMagic):], false)
}

func writeProtectedPeerKey(path string, key crypto.PrivKey) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("absolute key path required")
	}

	raw, err := crypto.MarshalPrivateKey(key)
	if err != nil {
		return err
	}
	defer wipePeerBytes(raw)

	blob, err := dpapi(raw, true)
	if err != nil {
		return err
	}
	defer wipePeerBytes(blob)

	data := append([]byte(peerKeyMagic), blob...)
	defer wipePeerBytes(data)

	if len(data) > 65536 {
		return fmt.Errorf("protected key too large")
	}

	f, err := os.OpenFile(path,
		os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}

	n, err := f.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}

	if err == nil {
		err = f.Sync()
	}

	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}

	if err != nil {
		return fmt.Errorf("protected key write incomplete: %w", err)
	}

	return nil
}

func generatePeerKey(path string) (peer.ID, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("absolute key path required")
	}

	key, _, err := crypto.GenerateEd25519Key(rand.Reader)
	if err != nil {
		return "", err
	}

	id, err := peer.IDFromPrivateKey(key)
	if err != nil {
		return "", err
	}

	if err = writeProtectedPeerKey(path, key); err != nil {
		return "", err
	}

	return id, nil
}
