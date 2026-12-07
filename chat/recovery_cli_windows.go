package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
	"golang.org/x/term"
)

func recoveryDestination(path string) error {
	if !filepath.IsAbs(path) {
		return errors.New("absolute destination path required")
	}

	_, err := os.Lstat(path)

	if err == nil {
		return os.ErrExist
	}

	if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	return nil
}

func recoveryMoveNew(src, dst string) error {
	s, err := syscall.UTF16PtrFromString(src)
	if err != nil {
		return err
	}

	d, err := syscall.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}

	// MOVEFILE_WRITE_THROUGH, without REPLACE_EXISTING.
	r, _, e := moveProc.Call(
		uintptr(unsafe.Pointer(s)),
		uintptr(unsafe.Pointer(d)),
		8,
	)

	if r == 0 {
		return &os.PathError{
			Op:   "recovery move",
			Path: dst,
			Err:  e,
		}
	}

	return nil
}

func writeNewRecovery(path string, data []byte) error {
	if err := recoveryDestination(path); err != nil {
		return err
	}

	f, err := os.CreateTemp(
		filepath.Dir(path), ".aurum-recovery-*",
	)

	if err != nil {
		return err
	}

	tmp := f.Name()
	defer os.Remove(tmp)
	defer f.Close()

	n, err := f.Write(data)

	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}

	if err != nil {
		return err
	}

	if err = f.Sync(); err != nil {
		return err
	}

	if err = f.Close(); err != nil {
		return err
	}

	return recoveryMoveNew(tmp, path)
}

func exportPeerRecovery(keyPath, out string, password []byte) (peer.ID, error) {
	if !filepath.IsAbs(keyPath) {
		return "", errors.New("absolute key path required")
	}

	if err := recoveryDestination(out); err != nil {
		return "", err
	}

	raw, err := readPeerKey(keyPath, false)
	if err != nil {
		return "", err
	}
	defer wipePeerBytes(raw)

	key, err := crypto.UnmarshalPrivateKey(raw)
	if err != nil {
		return "", err
	}

	id, err := peer.IDFromPrivateKey(key)
	if err != nil {
		return "", err
	}

	data, err := encryptPeerRecovery(raw, password)
	if err != nil {
		return "", err
	}

	if err = writeNewRecovery(out, data); err != nil {
		return "", err
	}

	return id, nil
}

func importPeerRecovery(in, keyPath string, password []byte, expected peer.ID) (peer.ID, error) {
	if !filepath.IsAbs(in) || expected == "" {
		return "", errors.New("absolute backup path and expected Peer ID required")
	}

	if err := recoveryDestination(keyPath); err != nil {
		return "", err
	}

	f, err := os.Open(in)
	if err != nil {
		return "", err
	}
	defer f.Close()

	max := len(recoveryMagic) + recoverySaltSize +
		recoveryOverhead + recoveryMaxPlain

	data, err := io.ReadAll(
		io.LimitReader(f, int64(max+1)),
	)

	if err != nil {
		return "", err
	}

	raw, err := decryptPeerRecovery(data, password)
	if err != nil {
		return "", err
	}
	defer wipePeerBytes(raw)

	key, err := crypto.UnmarshalPrivateKey(raw)
	if err != nil {
		return "", err
	}

	id, err := peer.IDFromPrivateKey(key)
	if err != nil {
		return "", err
	}

	if id != expected {
		return "", errors.New("recovered Peer ID mismatch")
	}

	stage, err := os.MkdirTemp(
		filepath.Dir(keyPath), ".aurum-import-*",
	)

	if err != nil {
		return "", err
	}

	tmp := filepath.Join(stage, "peer.dpapi")
	defer os.Remove(stage)
	defer os.Remove(tmp)

	if err = writeProtectedPeerKey(tmp, key); err != nil {
		return "", err
	}

	check, err := readPeerKey(tmp, false)
	if err != nil {
		return "", err
	}
	defer wipePeerBytes(check)

	if !bytes.Equal(raw, check) {
		return "", errors.New("DPAPI verification failed")
	}

	if err = recoveryMoveNew(tmp, keyPath); err != nil {
		return "", err
	}

	return id, nil
}

func recoveryPassword(prompt string) ([]byte, error) {
	fd := int(os.Stdin.Fd())

	if !term.IsTerminal(fd) {
		return nil, errors.New("interactive terminal required")
	}

	fmt.Fprint(os.Stderr, prompt)

	password, err := term.ReadPassword(fd)

	fmt.Fprintln(os.Stderr)

	if err != nil {
		wipePeerBytes(password)
		return nil, err
	}

	if err = validateRecoveryPassword(password); err != nil {
		wipePeerBytes(password)
		return nil, err
	}

	return password, nil
}

func runRecoveryCLI(keyPath, exportPath, importPath, expectedText string) error {
	if !filepath.IsAbs(keyPath) {
		return errors.New("absolute -key path required")
	}

	if (exportPath == "") == (importPath == "") {
		return errors.New("select exactly one recovery operation")
	}

	if exportPath != "" {
		if expectedText != "" {
			return errors.New("unexpected -expected-peer")
		}

		if err := recoveryDestination(exportPath); err != nil {
			return err
		}

		password, err := recoveryPassword("Backup password: ")
		if err != nil {
			return err
		}
		defer wipePeerBytes(password)

		confirm, err := recoveryPassword("Confirm password: ")
		if err != nil {
			return err
		}
		defer wipePeerBytes(confirm)

		if !bytes.Equal(password, confirm) {
			return errors.New("passwords do not match")
		}

		id, err := exportPeerRecovery(
			keyPath, exportPath, password,
		)

		if err != nil {
			return err
		}

		fmt.Println("PEER_ID:", id.String())
		fmt.Println("RECOVERY EXPORT COMPLETE")
		return nil
	}

	expected, err := peer.Decode(expectedText)
	if err != nil {
		return errors.New("valid -expected-peer required")
	}

	if err = recoveryDestination(keyPath); err != nil {
		return err
	}

	password, err := recoveryPassword("Recovery password: ")
	if err != nil {
		return err
	}
	defer wipePeerBytes(password)

	id, err := importPeerRecovery(
		importPath, keyPath, password, expected,
	)

	if err != nil {
		return err
	}

	fmt.Println("PEER_ID:", id.String())
	fmt.Println("RECOVERY IMPORT COMPLETE")
	return nil
}
