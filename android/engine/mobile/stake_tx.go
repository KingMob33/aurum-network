package mobile

import engine "aurum.local/chat-p2p"

func SignStake(mnemonic, op, from, src, dst, amount, account, sequence, height string) (string, error) {
	return engine.SignStake(mnemonic, op, from, src, dst, amount, account, sequence, height)
}
