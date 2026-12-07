package mobile

import engine "aurum.local/chat-p2p"

// SignTransfer is only exposed to native Java, never to the WebView bridge.
func SignTransfer(mnemonic, from, to, amount, account, sequence, height string) (string, error) {
	return engine.SignTransfer(mnemonic, from, to, amount, account, sequence, height)
}
