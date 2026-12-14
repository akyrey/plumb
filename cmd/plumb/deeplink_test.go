package main

import "testing"

func TestDeepLinkFragment(t *testing.T) {
	for _, tc := range []struct {
		name, in, want string
		wantErr        bool
	}{
		{name: "trail", in: "plumb://open#t=abc", want: "t=abc"},
		{name: "trail after slash", in: "plumb://open/#t=abc", want: "t=abc"},
		{name: "escaped fragment kept as typed", in: "plumb://open#t=a%20b", want: "t=a%20b"},
		{name: "no trail just focuses", in: "plumb://open", want: ""},
		{name: "scheme is case-insensitive", in: "PLUMB://open#x", want: "x"},
		{name: "other scheme", in: "https://open#x", wantErr: true},
		{name: "other action", in: "plumb://delete#x", wantErr: true},
		{name: "path not allowed", in: "plumb://open/etc#x", wantErr: true},
		{name: "garbage", in: "::", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := deepLinkFragment(tc.in)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("fragment = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFindDeepLink(t *testing.T) {
	if got, ok := findDeepLink([]string{"/Applications/Plumb.app/Contents/MacOS/plumb", "plumb://open#x"}); !ok || got != "plumb://open#x" {
		t.Errorf("found %q, %v", got, ok)
	}
	if _, ok := findDeepLink([]string{"plumb", "--demo"}); ok {
		t.Error("found a link in args without one")
	}
}
