// AURUM added: see VENDOR-MODIFICATIONS.md. Original upstream notices and license terms remain applicable.

// AURUM MODIFICATION NOTICE: This file was added by the AURUM project.
// See VENDOR-MODIFICATIONS.md for provenance.

package keeper

import (
	"context"
	"strings"
	"testing"

	types "github.com/cosmos/ibc-go/v10/modules/apps/27-interchain-accounts/host/types"
)

func TestAurumIBCReactivationLock(t *testing.T) {
	var target msgServer

	cases := []types.Params{
		{HostEnabled: true}, {AllowMessages: []string{"*"}}, {AllowMessages: []string{"/cosmos.bank.v1beta1.MsgSend"}},
	}

	for i, params := range cases {
		res, err := target.UpdateParams(
			context.Background(),
			&types.MsgUpdateParams{Params: params},
		)

		if res != nil || err == nil ||
			!strings.Contains(err.Error(), "AURUM_IBC_DISABLED") {
			t.Fatalf("case %d: expected IBC lock, got %v %v", i, res, err)
		}

		t.Logf("CASE %d: REACTIVATION BLOCKED", i+1)
	}

	res, err := target.UpdateParams(context.Background(), nil)

	if res != nil || err == nil ||
		!strings.Contains(err.Error(), "AURUM_IBC_DISABLED") {
		t.Fatal("nil message not rejected")
	}

	t.Log("NIL MESSAGE REJECTED")
}
