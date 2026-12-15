package streamingstore

import "testing"

func TestNameHintUsesPrecedenceOrder(t *testing.T) {
	t.Parallel()
	for title, want := range map[string]string{
		"Film.2020.NORDiC.DANiSH.1080p": "NORDiC",
		"Film.2020.DANiSH.MULTi.1080p":  "DANiSH",
		"Film.2020.MULTi.1080p.DK.WEB":  "MULTi",
		"Film.2020.1080p.DK.WEB-DL":     "DK",
		"Film-2020-DK-1080p":            "DK",
		"Film.2020.Nordic.1080p":        "NORDiC",
		"Film.2020.danish.1080p":        "DANiSH",
		"Film.2020.Multilingual.1080p":  "none",
		"Film.2020.DKDUB.1080p":         "none",
		"Film.2020.1080p.WEB-DL":        "none",
	} {
		if got := nameHint(title); got != want {
			t.Errorf("nameHint(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestReleaseGroupNameIsAlphanumericAfterLastDash(t *testing.T) {
	t.Parallel()
	for title, want := range map[string]string{
		"Film.2020.1080p.WEB-DL-NTb":    "ntb",
		"Film.2020.1080p.WEB-DL-NTb[1]": "ntb1",
		"Film-2020-Good Group!":         "goodgroup",
		"Film.2020.1080p.WEB-DL-":       "",
		"Film.2020.1080p.WEB.DL":        "",
	} {
		if got := releaseGroupName(title); got != want {
			t.Errorf("releaseGroupName(%q) = %q, want %q", title, got, want)
		}
	}
}
