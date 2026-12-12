package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestRecentModels(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	u := window{width: 948, height: 628}
	for i := range 18 {
		name := fmt.Sprintf("Модель %02d", i)
		u.names = append(u.names, name+".pth")
		u.indices = append(u.indices, "added_"+name+".index")
		u.selectModel(u.names[i])
	}
	if len(u.s.RecentModels) != 16 || u.s.RecentModels[15] != u.names[2] {
		t.Fatal(u.s.RecentModels)
	}
	u.surface.initFonts(96)
	defer u.surface.close()
	u.surface.resize(u.width, u.height)
	u.drawRecentModels(143, 877, 55, 34)
	if len(u.hits) >= 16 || len(u.hits) < 2 || len(u.s.RecentModels) != len(u.hits) {
		t.Fatal("overflow", u.hits)
	}
	x := 877
	for i, h := range u.hits {
		if h.x+h.width != x || h.x < 143 || h.key != "recent:"+u.names[17-i] {
			t.Fatal("position", h)
		}
		x = h.x - 6
	}
	u.click(u.hits[1], false)
	if u.s.Model != u.names[16] || u.s.Index != u.indices[16] || u.s.RecentModels[0] != u.s.Model || u.s.RecentModels[1] != u.names[17] || len(u.s.RecentModels) != len(u.hits) {
		t.Fatal(u.s)
	}
	u.click(hit{key: "recent:" + u.names[17]}, true)
	if u.s.Model != u.names[16] {
		t.Fatal("double click picked the neighbour")
	}
	u.s.Index = "manual.index"
	u.click(u.hits[1], false)
	if u.s.Index != "manual.index" {
		t.Fatal("reselect changed custom index")
	}
	u.openList(hit{"model", 143, 89, 734, 30})
	u.selectRow(17)
	if u.s.Index != u.indices[17] || u.s.RecentModels[0] != u.names[17] {
		t.Fatal(u.s)
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	must(t, saveJSON(path, u.s))
	var restored Settings
	must(t, readJSON(path, &restored))
	if !slices.Equal(restored.RecentModels, u.s.RecentModels) {
		t.Fatal("history not saved")
	}
	u.names = slices.Delete(u.names, 16, 17)
	u.rememberModel()
	if slices.Contains(u.s.RecentModels, "Модель 16.pth") {
		t.Fatal("missing model retained")
	}
}
