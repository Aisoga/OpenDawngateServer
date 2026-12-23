package accounts

import (
	"encoding/json"
	"strings"
	"testing"

	"dawngate/server/internal/store"
)

// The account's data download carries its item sets, nobody else's; the account's deletion removes them (ITEMSETS3).
func TestExportAndDeleteItemSets(t *testing.T) {
	st := store.New()
	defer st.Close()
	a, pw, err := CreateAccount(st, "shopper", t0)
	if err != nil {
		t.Fatal(err)
	}
	other, _, _ := CreateAccount(st, "other", t0)
	for id, name := range map[int64]string{a.UserID: "My start", other.UserID: "Someone else's"} {
		if _, err := st.SaveItemSet(id, store.ItemSet{Shaper: "PC_Alpha", Slot: 2, Name: name,
			Groups: []store.ItemSetGroup{{Name: "Start", Items: []string{"Basic_Life"}}, {Name: "Later"}}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.MarkItemSet(a.UserID, "PC_Alpha", 2); err != nil {
		t.Fatal(err)
	}
	exp, r := ExportAccount(st, "shopper", pw, t0)
	if r.Code != 0 {
		t.Fatalf("export %+v", r)
	}
	b, err := json.Marshal(exp)
	if err != nil {
		t.Fatal(err)
	}
	if want := `"itemSets":[{"shaper":"PC_Alpha","slot":2,"name":"My start","marked":true,"groups":[{"name":"Start",` +
		`"items":["Basic_Life"]},{"name":"Later","items":[]}]}]`; !strings.Contains(string(b), want) {
		t.Errorf("the export lacks %s:\n%s", want, b)
	}
	if strings.Contains(string(b), "Someone else") {
		t.Error("another account's set exported")
	}
	if r := DeleteAccount(st, "shopper", pw); r.Code != 0 {
		t.Fatalf("delete %+v", r)
	}
	if sets, err := st.ItemSets(a.UserID); err != nil || len(sets) != 0 {
		t.Errorf("sets after the deletion %+v %v", sets, err)
	}
	if sets, _ := st.ItemSets(other.UserID); len(sets) != 1 {
		t.Errorf("the other's sets %+v", sets)
	}
}
