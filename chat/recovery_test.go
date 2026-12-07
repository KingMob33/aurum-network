package main

import (
	"bytes"
	"crypto/rand"
	"testing"

	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestPortablePeerRecovery(t *testing.T) {
	password := []byte("AURUM-TEST-ONLY-recovery-password")
	defer wipePeerBytes(password)

	key, _, err := crypto.GenerateEd25519Key(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	expected, err := peer.IDFromPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}

	raw, err := crypto.MarshalPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	defer wipePeerBytes(raw)

	backup, err := encryptPeerRecovery(raw, password)
	if err != nil {
		t.Fatal(err)
	}

	if bytes.Contains(backup, raw) {
		t.Fatal("plaintext key found in backup")
	}

	restored, err := decryptPeerRecovery(backup, password)
	if err != nil {
		t.Fatal(err)
	}
	defer wipePeerBytes(restored)

	if !bytes.Equal(raw, restored) {
		t.Fatal("recovered key differs")
	}

	restoredKey, err := crypto.UnmarshalPrivateKey(restored)
	if err != nil {
		t.Fatal(err)
	}

	actual, err := peer.IDFromPrivateKey(restoredKey)
	if err != nil || actual != expected {
		t.Fatal("recovered Peer ID differs")
	}

	t.Log("RECOVERY ROUNDTRIP: PASS")
	t.Log("ORIGINAL PEER ID PRESERVED: PASS")

	second, err := encryptPeerRecovery(raw, password)
	if err != nil {
		t.Fatal(err)
	}

	if bytes.Equal(backup, second) {
		t.Fatal("backup randomness missing")
	}

	t.Log("RANDOMIZED BACKUP: PASS")

	wrong := []byte("AURUM-WRONG-TEST-PASSWORD")
	defer wipePeerBytes(wrong)

	if _, err = decryptPeerRecovery(backup, wrong); err == nil {
		t.Fatal("wrong password accepted")
	}

	t.Log("WRONG PASSWORD REJECTED: PASS")

	damaged := append([]byte(nil), backup...)
	damaged[len(damaged)-1] ^= 1

	if _, err = decryptPeerRecovery(damaged, password); err == nil {
		t.Fatal("tampered backup accepted")
	}

	t.Log("TAMPERED BACKUP REJECTED: PASS")

	damaged = append([]byte(nil), backup...)
	damaged[len(recoveryMagic)] ^= 1

	if _, err = decryptPeerRecovery(damaged, password); err == nil {
		t.Fatal("modified salt accepted")
	}

	t.Log("MODIFIED SALT REJECTED: PASS")

	if _, err = decryptPeerRecovery(backup[:10], password); err == nil {
		t.Fatal("truncated backup accepted")
	}

	if _, err = decryptPeerRecovery(
		make([]byte, 65536), password,
	); err == nil {
		t.Fatal("oversized backup accepted")
	}

	if _, err = encryptPeerRecovery(
		raw, []byte("short"),
	); err == nil {
		t.Fatal("weak length accepted")
	}

	t.Log("INVALID INPUT REJECTED: PASS")
}
