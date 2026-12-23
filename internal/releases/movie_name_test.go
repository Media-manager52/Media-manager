package releases

import "testing"

func TestMovieNameCarriesYear(t *testing.T) {
	for _, test := range []struct {
		title, release string
		year           uint16
		want           bool
	}{
		{"Logan", "Logan.2017.1080p.BluRay", 2017, true},
		{"Logan", "Logan.Lucky.2017.1080p.BluRay", 2017, false},
		{"Wonder", "Wonder.Woman.2017.2160p", 2017, false},
		{"Barbie", "Barbie.Skipper.and.the.Big.Babysitting.Adventure.2023.DANiSH.1080p", 2023, false},
		{"Pinocchio", "Pinocchio.A.True.Story.2022.1080p", 2022, false},
		{"Logan", "Logan.1080p.WEB-DL", 2017, false},
		// Editions, languages and the first part belong to the film.
		{"F1", "F1.The.Movie.2025.2160p", 2025, true},
		{"Dune", "Dune.Part.One.2021.1080p", 2021, true},
		{"World War Z", "World.War.Z.EXTENDED.2013.1080p", 2013, true},
		{"Woodstock", "Woodstock.Directors.Cut.1970.1080p", 1970, true},
		{"The Third Man", "The.Third.Man.Criterion.Collection.1949.1080p", 1949, true},
		{"Bambi", "Bambi.DANiSH.1942.1080p", 1942, true},
		{"Toy Story", "Toy.Story.I.1995.720p", 1995, true},
		{"Flee", "Flee.aka.Flugt.2021.DANISH.1080p", 2021, true},
		// A Danish upload may carry the film's Danish subtitle.
		{"Barken Margrethe", "Barken.Margrethe.af.Danmark.1934.DANiSH.1080p", 1934, true},
		{"Dirch Passer Komiker", "Dirch.Passer.Komiker.S01.2026.DANiSH.1080p", 2026, false},
		{"Bambi", "Bambi.DKDUB.1942.1080p", 1942, true},
		{"Frozen", "Frozen.DK.2013.1080p", 2013, true},
		{"Avatar", "Avatar.Collectors.Edition.2009.1080p", 2009, true},
		{"Logan", "Logan.1080p.BluRay.DTS.5.1.x264.2017-GRP", 2017, true},
		{"Dune", "Dune.Pt.1.2021.1080p", 2021, true},
		{"The Danish Girl", "The.Danish.Girl.Spin.Off.2015.1080p", 2015, false},
		// A series of the same name and year.
		{"Lucky", "Lucky.2026.DANiSH.S01E07.1080p", 2026, false},
		{"Lucky", "Lucky.2026.Season.1.1080p", 2026, false},
		{"Lucky", "Lucky.2026.S01E07.1080p", 2026, false},
		// Years in titles.
		{"1917", "1917.2019.1080p", 2019, true},
		{"2012", "2012.2009.1080p", 2009, true},
		{"Blade Runner 2049", "Blade.Runner.2049.2017.1080p", 2017, true},
		{"SummerSlam 2026 Sunday", "SummerSlam.Sunday.2026.1080p", 2026, true},
	} {
		if got := MovieNameCarriesYear(test.release, test.year, []string{test.title}); got != test.want {
			t.Errorf("%s for %s (%d): %v", test.release, test.title, test.year, got)
		}
	}
}

func TestMovieNameCarriesTwoOfItsTitles(t *testing.T) {
	if !MovieNameCarriesYear("Druk.Another.Round.2020.DANiSH.1080p", 2020, []string{"Druk", "Another Round"}) {
		t.Error("a name with both titles is the film")
	}
	if MovieNameCarriesYear("Druk.Another.Story.2020.1080p", 2020, []string{"Druk", "Another Round"}) {
		t.Error("another film with the same first word")
	}
}

func TestMovieBoxSet(t *testing.T) {
	for release, want := range map[string]bool{
		"Toy.Story.Trilogy.1080p.BluRay":                true,
		"Toy.Story.Collection.1995-2019.2160p":          true,
		"Toy Story Complete Collection 1080p":           true,
		"Toy.Story.1995-2019.1080p":                     true,
		"Toy.Story.Quadrilogie.German.DL.1080p":         true,
		"Toy.Story.The.Collection.1995.1080p":           true,
		"Toy.Story.4K.Collection.1995.2160p":            true,
		"Toy.Story.1-4.Collection.1080p.BluRay":         true,
		"Toy.Story.1995.Trilogy.1080p.BluRay":           true,
		"Toy.Story.1995.2019.Collection.1080p":          true,
		"Toy Story (1995) - 2023.12.22 - HD-1080p":      false,
		"Toy.Story.1995.1080p.BluRay":                   false,
		"Toy.Story.1995.Criterion.Collection.1080p":     false,
		"Toy.Story.The.Criterion.Collection.1995.1080p": false,
		"Toy Story (1995-1996) DVD":                     false, // cinema and disc year
		"Toy Story (1995) - 2023-12-22 - HD-1080p":      false, // the upload's date
		"Another.Film.Trilogy.1080p":                    false,
		"Toy.Story.1995.1080p.from.the.Trilogy.Box-GRP": false,
	} {
		if got := MovieBoxSet(release, []string{"Toy Story"}); got != want {
			t.Errorf("MovieBoxSet(%s) = %v", release, got)
		}
	}
	if MovieBoxSet("The.Holiday.Trilogy.2020.1080p", []string{"The Holiday Trilogy"}) {
		t.Error("a film named Trilogy is one film")
	}
}

func TestTitleMatchesOtherSpellings(t *testing.T) {
	for _, test := range []struct{ title, release string }{
		{"Shōgun", "Shogun.S01.1080p"},
		{"PAW PATROL: LA PELÍCULA", "Paw.Patrol.La.Pelicula.2021"},
		{"Miś", "Mis.1981.1080p"},
		{"Małgorzata", "Malgorzata.2020"},
		{"S.W.A.T.", "SWAT.S01.1080p"},
		{"R.I.P.D. 2", "RIPD.2.2022.1080p"},
		{"The Man from U.N.C.L.E.", "The.Man.from.UNCLE.2015"},
		{"L.A. Confidential", "LA.Confidential.1997"},
		{"L.A. Confidential", "L.A.Confidential.1997"},
		{"Rita & Krokodille", "Rita.og.Krokodille.2018"},
		{"Rita & Krokodille", "Rita.and.Krokodille.2018"},
		// The accent written as its own character.
		{"Pokémon", "Pokemon.2019"},
	} {
		if !TitleMatches(test.release, test.title) {
			t.Errorf("%s does not match %s", test.release, test.title)
		}
	}
	if TitleMatches("Swatting.2020", "S.W.A.T.") || TitleMatches("Mr.T.2020", "MrT") {
		t.Error("initials joined with a neighbouring word")
	}
	// Marks in other scripts are part of the letter.
	if got := foldTitle("ガンダム"); got != "ガンダム" {
		t.Errorf("fold changed Japanese: %q", got)
	}
}
