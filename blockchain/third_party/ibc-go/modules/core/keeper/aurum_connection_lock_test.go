// AURUM added: see VENDOR-MODIFICATIONS.md. Original upstream notices and license terms remain applicable.

// AURUM MODIFICATION NOTICE: This file was added by the AURUM project.
// See VENDOR-MODIFICATIONS.md for provenance.

package keeper

import (
	"context"
	"strings"
	"testing"

	connectiontypes "github.com/cosmos/ibc-go/v10/modules/core/03-connection/types"
)

func TestAurumIBCConnectionLock(t *testing.T) {
	var k Keeper

	for _, value := range []uint64{
		0,
		1,
		29_999_999_999,
		30_000_000_001,
		60_000_000_000,
	} {
		res, err := k.UpdateConnectionParams(
			context.Background(),
			&connectiontypes.MsgUpdateParams{
				Params: connectiontypes.Params{
					MaxExpectedTimePerBlock: value,
				},
			},
		)

		if res != nil || err == nil ||
			!strings.Contains(err.Error(), "AURUM_IBC_CONNECTION_LOCK") {
			t.Fatalf("unexpected result for %d: %v %v", value, res, err)
		}

		t.Logf("PARAMETER %d: REJECTED", value)
	}

	res, err := k.UpdateConnectionParams(context.Background(), nil)

	if res != nil || err == nil ||
		!strings.Contains(err.Error(), "AURUM_IBC_CONNECTION_LOCK") {
		t.Fatal("nil message not rejected")
	}

	t.Log("NIL MESSAGE: REJECTED")
}
