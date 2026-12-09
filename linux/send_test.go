package main

import "os"

import "testing"

func TestSendAmounts(t *testing.T) {

	valid := map[string]uint64{
		"0.05":       5000000,
		"0.00000001": 1,
		"1":          100000000,
		"0.2":        20000000,
		"1000000":    100000000000000,
	}

	for input, expected := range valid {

		actual, err := parseAmount(input)

		if err != nil || actual != expected {
			t.Fatalf("Unexpected amount: %q", input)
		}
	}

	for _, input := range []string{
		"0", "-1", "1e2", "0.000000001",
		"1000001", "NaN", "1,2", "",
	} {

		if _, err := parseAmount(input); err == nil {
			t.Fatalf("Accepted invalid amount: %q", input)
		}
	}
}

func TestSendAddressChecksum(t *testing.T) {

	valid := "aur1w59tn72s0qrz2dlkyyryk4rez9epuyv2y6tzmm"

	if !validSendAddress(valid) {
		t.Fatal("Valid address rejected")
	}

	bad := valid[:len(valid)-1] + "q"

	if validSendAddress(bad) {
		t.Fatal("Invalid checksum accepted")
	}
}

func TestSendJournal(t *testing.T) {

	dir := t.TempDir()

	p := pendingTransfer{
		From:    "aur1w59tn72s0qrz2dlkyyryk4rez9epuyv2y6tzmm",
		To:      "aur1gk65qaqjyrjeshfpfqdk6r3kp9g99e08tpm5u3",
		Hash:    "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		Amount:  "5000000",
		Timeout: "9999",
	}

	if err := savePending(dir, p); err != nil {
		t.Fatal(err)
	}

	actual, err := loadPending(dir, p.From)

	if err != nil || actual != p {
		t.Fatal("Journal recovery failed")
	}

	if err := savePending(dir, p); err == nil {
		t.Fatal("Duplicate journal accepted")
	}
}

func TestWalletOperationLock(t *testing.T) {

	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	address := "aur1qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqq4xp9yx"

	release, err := walletOperationLock(dir, address)

	if err != nil {
		t.Fatal(err)
	}

	defer release()

	other, err := walletOperationLock(dir, address)

	if err == nil {
		other()
		t.Fatal("Concurrent operation accepted")
	}
}
