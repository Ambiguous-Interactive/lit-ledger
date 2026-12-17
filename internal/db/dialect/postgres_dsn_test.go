package dialect

import (
	"strings"
	"testing"
)

func TestPostgresDSNOverridesSearchPath(t *testing.T) {
	for _, tc := range []struct {
		name string
		dsn  string
		want bool
	}{
		{name: "url without controls", dsn: "postgres://app:secret@db:5432/lit?sslmode=require&application_name=a+b"},
		{name: "postgresql url scheme", dsn: "postgresql://app@db/lit"},
		{name: "keyword value without controls", dsn: "host = db dbname = 'lit ledger' user=app sslmode=require"},
		{name: "keyword value with escaped space", dsn: `host=db password=a\ b dbname=lit`},
		{name: "url options", dsn: "postgres://app@db/lit?options=-c%20search_path%3Dx", want: true},
		{name: "url empty options", dsn: "postgres://app@db/lit?sslmode=disable&options=", want: true},
		{name: "url search_path", dsn: "postgres://app@db/lit?search_path=x", want: true},
		{name: "url uppercase search_path", dsn: "postgres://app@db/lit?SEARCH_PATH=x", want: true},
		{name: "url mixed case options", dsn: "postgres://app@db/lit?Options=x", want: true},
		{name: "url whitespace-padded options", dsn: "postgres://app@db/lit?options%20=x", want: true},
		{name: "keyword options", dsn: "host=db options='-c search_path=x'", want: true},
		{name: "keyword empty quoted options", dsn: "host=db options = ''", want: true},
		{name: "keyword uppercase options", dsn: "host=db OPTIONS='-c search_path=x'", want: true},
		{name: "keyword mixed case search_path", dsn: "host=db Search_Path=x", want: true},
		{name: "keyword after quoted value", dsn: "password='a b' search_path=x", want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := PostgresDSNOverridesSearchPath(tc.dsn)
			if err != nil {
				t.Fatalf("PostgresDSNOverridesSearchPath() error = %v", err)
			}
			if got != tc.want {
				t.Fatalf("PostgresDSNOverridesSearchPath() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPostgresDSNOverridesSearchPathRejectsMalformedWithoutEchoingSecrets(t *testing.T) {
	const secret = "hunter2"
	for _, tc := range []struct {
		name string
		dsn  string
	}{
		{name: "empty", dsn: "  "},
		{name: "bad url escape", dsn: "postgres://app:" + secret + "@db/lit?options=%"},
		{name: "bad url host", dsn: "postgres://app:" + secret + "@db:port/lit"},
		{name: "keyword missing equals", dsn: "host=db " + secret},
		{name: "keyword empty key", dsn: "host=db =" + secret},
		{name: "keyword unterminated quote", dsn: "host=db password='" + secret},
		{name: "keyword trailing backslash", dsn: "host=db password=" + secret + `\`},
		{name: "keyword key with whitespace", dsn: "password=" + secret + " x options='-c search_path=evil'"},
		{name: "keyword missing separator", dsn: "host db password=" + secret},
		{name: "keyword empty trailing value", dsn: "password=" + secret + " dbname="},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := PostgresDSNOverridesSearchPath(tc.dsn)
			if err == nil {
				t.Fatal("PostgresDSNOverridesSearchPath() error = nil, want syntax error")
			}
			if strings.Contains(err.Error(), secret) {
				t.Fatalf("error %q echoes the connection string secret", err)
			}
		})
	}
}

func TestIsPostgresURL(t *testing.T) {
	for dsn, want := range map[string]bool{
		"postgres://db/lit":     true,
		" postgresql://db/lit ": true,
		"host=db dbname=lit":    false,
		"mysql://db/lit":        false,
	} {
		if got := IsPostgresURL(dsn); got != want {
			t.Errorf("IsPostgresURL(%q) = %v, want %v", dsn, got, want)
		}
	}
}
