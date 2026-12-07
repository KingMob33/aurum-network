// AURUM modified: see VENDOR-MODIFICATIONS.md. Original upstream notices and license terms remain applicable.

// AURUM MODIFICATION NOTICE: This file was modified by the AURUM project.
// Original upstream copyright and license remain applicable.
// See VENDOR-MODIFICATIONS.md for provenance.

package types

const (
	// DefaultControllerEnabled is the default value for the controller param (set to true)
	DefaultControllerEnabled = false
)

// NewParams creates a new parameter configuration for the controller submodule
func NewParams(enableController bool) Params {
	return Params{
		ControllerEnabled: enableController,
	}
}

// DefaultParams is the default parameter configuration for the controller submodule
func DefaultParams() Params {
	return NewParams(DefaultControllerEnabled)
}
