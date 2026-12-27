package automation

import (
	"strings"
	"testing"
)

func TestGuidanceProjection(t *testing.T) {
	const private = "synthetic-private"
	for _, tc := range []struct{ note, want string }{
		{"先檢查環境", "版本"}, {"確認權限", "角色"}, {"查逾時", "延遲"}, {"再想想", "重新檢視"},
	} {
		got := guidanceText(GuidanceFocus(tc.note + " " + private))
		if !strings.Contains(got, tc.want) || strings.Contains(got, private) {
			t.Fatal("unexpected PM guidance")
		}
	}
	if guidanceText(private) != "" || guidanceText("") != "" {
		t.Fatal("ignored focus became an instruction")
	}
}
