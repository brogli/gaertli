// Requirements: FR-UX-18, OSS-01, OSS-05

package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestCheckReportsOnlyDisallowedLicences(t *testing.T) {
	tests := []struct {
		name string
		deps []Dependency
		want []Dependency
	}{
		{
			name: "every licence allowed",
			deps: []Dependency{
				{Name: "a", Version: "1.0.0", Licence: "MIT"},
				{Name: "b", Version: "1.0.0", Licence: "BSD-3-Clause"},
				{Name: "c", Version: "1.0.0", Licence: "Apache-2.0"},
				{Name: "d", Version: "1.0.0", Licence: "ISC"},
			},
			want: nil,
		},
		{
			name: "a GPL-3.0 and a weak-copyleft MPL-2.0 dependency among allowed ones",
			deps: []Dependency{
				{Name: "a", Version: "1.0.0", Licence: "MIT"},
				{Name: "b", Version: "1.0.0", Licence: "BSD-3-Clause"},
				{Name: "c", Version: "1.0.0", Licence: "GPL-3.0"},
				{Name: "d", Version: "1.0.0", Licence: "Apache-2.0"},
				{Name: "e", Version: "1.0.0", Licence: "MPL-2.0"},
			},
			want: []Dependency{
				{Name: "c", Version: "1.0.0", Licence: "GPL-3.0"},
				{Name: "e", Version: "1.0.0", Licence: "MPL-2.0"},
			},
		},
		{
			name: "PSF-2.0 and a choice with one allowed licence",
			deps: []Dependency{
				{Name: "a", Version: "1.0.0", Licence: "PSF-2.0"},
				{Name: "b", Version: "1.0.0", Licence: "(MPL-2.0 OR Apache-2.0)"},
				{Name: "c", Version: "1.0.0", Licence: "GPL-3.0 OR MIT"},
			},
			want: nil,
		},
		{
			name: "a choice without an allowed licence, and a compound with AND",
			deps: []Dependency{
				{Name: "a", Version: "1.0.0", Licence: "(GPL-3.0 OR EPL-2.0)"},
				{Name: "b", Version: "1.0.0", Licence: "MIT AND GPL-3.0"},
			},
			want: []Dependency{
				{Name: "a", Version: "1.0.0", Licence: "(GPL-3.0 OR EPL-2.0)"},
				{Name: "b", Version: "1.0.0", Licence: "MIT AND GPL-3.0"},
			},
		},
		{
			name: "anything but IDs joined by OR in at most one pair of parentheses, though it names an allowed licence",
			deps: []Dependency{
				{Name: "and", Version: "1.0.0", Licence: "(MIT OR GPL-3.0) AND GPL-3.0"},
				{Name: "with", Version: "1.0.0", Licence: "GPL-3.0 WITH Classpath-exception-2.0 OR MIT"},
				{Name: "nested", Version: "1.0.0", Licence: "((MIT OR GPL-3.0))"},
				{Name: "inner", Version: "1.0.0", Licence: "MIT OR (GPL-3.0)"},
				{Name: "unbalanced", Version: "1.0.0", Licence: "(MIT OR GPL-3.0"},
				{Name: "empty", Version: "1.0.0", Licence: "MIT OR "},
			},
			want: []Dependency{
				{Name: "and", Version: "1.0.0", Licence: "(MIT OR GPL-3.0) AND GPL-3.0"},
				{Name: "with", Version: "1.0.0", Licence: "GPL-3.0 WITH Classpath-exception-2.0 OR MIT"},
				{Name: "nested", Version: "1.0.0", Licence: "((MIT OR GPL-3.0))"},
				{Name: "inner", Version: "1.0.0", Licence: "MIT OR (GPL-3.0)"},
				{Name: "unbalanced", Version: "1.0.0", Licence: "(MIT OR GPL-3.0"},
				{Name: "empty", Version: "1.0.0", Licence: "MIT OR "},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Check(tt.deps)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Check() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestCheckAllowsOFLForTheBundledFontsOnly(t *testing.T) {
	text := Dependency{Name: "@fontsource-variable/inter", Version: "5.3.0", Licence: "OFL-1.1"}
	mono := Dependency{Name: "@fontsource-variable/jetbrains-mono", Version: "5.3.0", Licence: "OFL-1.1"}
	other := Dependency{Name: "some-lib", Version: "1.0.0", Licence: "OFL-1.1"}

	got := Check([]Dependency{text, mono, other})

	if want := []Dependency{other}; !reflect.DeepEqual(got, want) {
		t.Errorf("Check() = %+v, want %+v", got, want)
	}
}

func TestCheckAllowsEPLChoiceForElkjsOnly(t *testing.T) {
	const choice = "EPL-2.0 OR GPL-3.0-or-later"
	elk := Dependency{Name: "elkjs", Version: "0.12.1", Licence: choice}
	other := Dependency{Name: "some-lib", Version: "1.0.0", Licence: choice}
	gplOnly := Dependency{Name: "elkjs", Version: "0.12.1", Licence: "GPL-3.0-or-later"}

	got := Check([]Dependency{elk, other, gplOnly})

	if want := []Dependency{other, gplOnly}; !reflect.DeepEqual(got, want) {
		t.Errorf("Check() = %+v, want %+v", got, want)
	}
}

func TestCheckAllowsUnlicense(t *testing.T) {
	if got := Check([]Dependency{{Name: "robust-predicates", Version: "3.0.3", Licence: "Unlicense"}}); len(got) != 0 {
		t.Errorf("Check() = %+v, want none", got)
	}
}

func TestNoticesStateWhichLicenceElkjsIsUsedUnderAndWhereItsSourceIs(t *testing.T) {
	got := Notices([]Dependency{{Name: "elkjs", Version: "0.12.1", Licence: "EPL-2.0 OR GPL-3.0-or-later", Text: "EPL text"}})

	for _, want := range []string{
		"elkjs 0.12.1\nEPL-2.0 (offered as \"EPL-2.0 OR GPL-3.0-or-later\"; Gärtli uses EPL-2.0)\n\n",
		"https://github.com/kieler/elkjs (tag 0.12.1)",
		"https://github.com/eclipse-elk/elk.\n\nEPL text",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Notices() lacks %q:\n%s", want, got)
		}
	}
}

func TestNoticesRendersOneParagraphPerDependency(t *testing.T) {
	deps := []Dependency{
		{Name: "foo", Version: "1.2.0", Licence: "MIT", Text: "Copyright foo authors"},
		{Name: "bar", Version: "0.9.1", Licence: "BSD-3-Clause", Text: "Copyright bar authors"},
		{Name: "baz", Version: "3.0.0", Licence: "Apache-2.0", Text: "Copyright baz authors"},
	}

	out := Notices(deps)

	for _, d := range deps {
		if !strings.Contains(out, d.Name) || !strings.Contains(out, d.Version) || !strings.Contains(out, d.Licence) || !strings.Contains(out, d.Text) {
			t.Errorf("Notices() missing %+v in:\n%s", d, out)
		}
	}
	if sections := strings.Count(out, noticeSeparator) + 1; sections != len(deps) {
		t.Errorf("Notices() has %d sections, want %d", sections, len(deps))
	}
}

func TestNoticesCreditCodeAdaptedFromLazygit(t *testing.T) {
	if violations := Check(adaptedCode); len(violations) > 0 {
		t.Errorf("adapted code with a licence outside the allow-list: %v", violations)
	}
	notices := Notices(adaptedCode)
	for _, want := range []string{"github.com/jesseduffield/lazygit", "Copyright (c) 2018 Jesse Duffield", "Permission is hereby granted"} {
		if !strings.Contains(notices, want) {
			t.Errorf("notices lack %q:\n%s", want, notices)
		}
	}
}

func TestNoticesCreditTheFourDarkThemes(t *testing.T) {
	if violations := Check(themeCredits); len(violations) > 0 {
		t.Errorf("theme credits with a licence outside the allow-list: %v", violations)
	}
	notices := Notices(themeCredits)
	for _, want := range []string{
		"Copyright (c) morhetz",
		"Copyright (c) 2021 Catppuccin",
		"Copyright (c) 2016-present Sven Greb",
		"Copyright (c) 2023 Dracula Theme",
	} {
		if !strings.Contains(notices, want) {
			t.Errorf("notices lack %q:\n%s", want, notices)
		}
	}
}
