package engine

import (
    "encoding/json"
    "os"
    "testing"
)

func TestAurumExportSDKFixtures(t *testing.T) {
    path := os.Getenv("AURUM_AUDIT_FIXTURES")
    if path == "" { t.Skip("Audit fixture path not configured") }

    from := "aur19rl4cm2hmr8afy4kldpxz3fka4jguq0a69v8uw"
    to := "aur19wx4kydjyk36lkngeavqua60mhvvrudzly6rnt"
    src := "aurvaloper1vl2pkk7qpppw2cps8rvge4sd82pyum6enlwke9"
    dst := "aurvaloper1j77ztts05pwvaqqp7rg9y8qgam6jszruv67423"

    fixtures := map[string]json.RawMessage{}

    raw, err := SignTransfer(testMnemonic,from,to,"100000000","13","5","80000")
    if err != nil { t.Fatal(err) }
    fixtures["send"] = json.RawMessage(raw)

    for _, op := range []string{"delegate","undelegate","redelegate","claim"} {
        destination, amount := "", "100000000"
        if op == "redelegate" { destination = dst }
        if op == "claim" { amount = "0" }

        raw, err := SignStake(testMnemonic,op,from,src,destination,amount,"13","5","80000")
        if err != nil { t.Fatal(err) }
        fixtures[op] = json.RawMessage(raw)
    }

    data, err := json.MarshalIndent(fixtures,"","  ")
    if err != nil { t.Fatal(err) }
    if err = os.WriteFile(path,data,0600); err != nil { t.Fatal(err) }

    t.Log("Five synthetic signed fixtures generated; no broadcast")
}