// Package mobile is the narrow Java binding surface.
package mobile

import engine "aurum.local/chat-p2p"

func Start(root, caPath, mnemonic, historyKey string) (string, error) {
	return engine.Start(root, caPath, mnemonic, historyKey)
}
func Request(method, path, token, body string) string {
	return engine.Request(method, path, token, body)
}

func NewMnemonic() (string, error)                  { return engine.NewMnemonic() }
func WalletAddress(mnemonic string) (string, error) { return engine.WalletAddress(mnemonic) }

func HistoryFailed() bool { return engine.HistoryFailed() }
