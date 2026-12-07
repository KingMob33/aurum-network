// AURUM modified: see VENDOR-MODIFICATIONS.md. Original upstream notices and license terms remain applicable.

// AURUM MODIFICATION NOTICE: This file was modified by the AURUM project.
// Original upstream copyright and license remain applicable.
// See VENDOR-MODIFICATIONS.md for provenance.

package types

const (
	// DefaultSendEnabled enabled
	DefaultSendEnabled = false
	// DefaultReceiveEnabled enabled
	DefaultReceiveEnabled = false
)

// NewParams creates a new parameter configuration for the ibc transfer module
func NewParams(enableSend, enableReceive bool) Params {
	return Params{
		SendEnabled:    enableSend,
		ReceiveEnabled: enableReceive,
	}
}

// DefaultParams is the default parameter configuration for the ibc-transfer module
func DefaultParams() Params {
	return NewParams(DefaultSendEnabled, DefaultReceiveEnabled)
}
