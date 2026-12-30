package guard

import (
	"strings"
	"testing"
	"time"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

const (
	testPEM = "-----BEGIN RSA PRIVATE KEY-----\nMIIEvAIBADANBgkqhkiG9w0BAQEFAASC\nabcDEF123xyz\n-----END RSA PRIVATE KEY-----" // hygiene:synthetic-test-fixture
	testAWS = "AKIAIOSFODNN7EXAMPLE"
	testJWT = "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTYifQ.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c"
)

func TestNewSecretMasker(t *testing.T) {
	var m ds.SecretMasker = NewSecretMasker()
	if m == nil {
		t.Fatal("NewSecretMasker returned nil")
	}
}

func TestSecretMasker_Mask_Table(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"pem block in text", "before\n" + testPEM + "\nafter", "before\n[MASKED]\nafter"},
		{"two pem blocks", "a\n" + testPEM + "\nb\n" + testPEM + "\nc", "a\n[MASKED]\nb\n[MASKED]\nc"},
		{"pem without end", "head\n-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkq\nmore text", "head\n[MASKED]"}, // hygiene:synthetic-test-fixture
		{"pem openssh", "-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXk\n-----END OPENSSH PRIVATE KEY-----\n", "[MASKED]\n"}, // hygiene:synthetic-test-fixture
		{"aws akia", "id " + testAWS + " end", "id [MASKED] end"},
		{"aws asia", "id " + "ASIA" + "IOSFODNN7EXAMPLE end", "id [MASKED] end"},
		{"jwt", "jwt " + testJWT + " end", "jwt [MASKED] end"},
		{"bearer", "Bearer abc123XYZ.def", "Bearer [MASKED]"},
		{"bearer in header", `curl -H "Authorization: Bearer abc123" url`, `curl -H "Authorization: Bearer [MASKED]" url`},
		{"basic auth", "Authorization: Basic dXNlcjpwYXNz", "Authorization: Basic [MASKED]"},
		{"password equals", "password=hunter2", "password=[MASKED]"},
		{"json api key", `{"api_key": "abc123", "user": "bob"}`, `{"api_key": "[MASKED]", "user": "bob"}`},
		{"yaml token", "name: app\ntoken: abc\nport: 80", "name: app\ntoken: [MASKED]\nport: 80"},
		{"quoted with spaces", `password="a b c"`, `password="[MASKED]"`},
		{"single quoted", "secret='s3cr3t value'", "secret='[MASKED]'"},
		{"env style key", "AWS_SECRET_ACCESS_KEY=wJalrXUtnFEMI", "AWS_SECRET_ACCESS_KEY=[MASKED]"},
		{"prefixed key", "client_secret: xyz\naccess_token = qrs", "client_secret: [MASKED]\naccess_token = [MASKED]"},
		{"upper case key", "PASSWD: Zz9\nTOKEN=Qq1", "PASSWD: [MASKED]\nTOKEN=[MASKED]"},
		{"private key field", "private_key: abcdef", "private_key: [MASKED]"},
		{"go assign", "password := hunter2", "password := [MASKED]"},
		{"unterminated quote", "token=\"abc def\nnext=1", "token=\"[MASKED]\"\nnext=1"},
		{"flow map comma stays in the value", "{token: abc, user: x}", "{token: [MASKED] user: x}"},
		{"crlf lines", "password=abc\r\nnext=1\r\n", "password=[MASKED]\r\nnext=1\r\n"},
		{"non ascii text", "a\u00e7\u00e3o \u00c9\npassword=x\n\u00e7\u00e3", "a\u00e7\u00e3o \u00c9\npassword=[MASKED]\n\u00e7\u00e3"},
		{"empty value keeps next line", "password:\nnext: line", "password:\nnext: line"},
	}
	m := NewSecretMasker()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := m.Mask(tc.in); got != tc.want {
				t.Fatalf("Mask(%q)\n got  %q\n want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestSecretMasker_Mask_NormalTextUnchanged(t *testing.T) {
	texts := []string{
		"",
		"The quick brown fox jumps over the lazy dog.\nSee docs/a.md#L1-3 for details.",
		"func add(a, b int) int {\n\treturn a + b\n}\n",
		"# Title\n\n- item one\n- item two: done\n",
		"user=alice host=example.org port=5432",
		"Asia and Africa\nthe token is a word here\n",
	}
	m := NewSecretMasker()
	for _, in := range texts {
		if got := m.Mask(in); got != in {
			t.Errorf("Mask(%q) = %q, want the same text", in, got)
		}
	}
}

func TestSecretMasker_Mask_MaskedTextUnchanged(t *testing.T) {
	texts := []string{"[MASKED]", "value [MASKED] stays", "password=[MASKED]", "Bearer [MASKED]", `"api_key": "[MASKED]"`}
	m := NewSecretMasker()
	for _, in := range texts {
		if got := m.Mask(in); got != in {
			t.Errorf("Mask(%q) = %q, want the same text", in, got)
		}
	}
}

func TestSecretMasker_Mask_Idempotent(t *testing.T) {
	m := NewSecretMasker()
	once := m.Mask(mixedCorpus(20 * 1024))
	if strings.Count(once, "[MASKED]") < 10 {
		t.Fatalf("the corpus holds too few secrets: %d", strings.Count(once, "[MASKED]"))
	}
	if twice := m.Mask(once); twice != once {
		t.Fatal("masking twice gives another text than masking once")
	}
	for _, in := range []string{"token=" + testJWT, "Authorization: Bearer " + testJWT, "private_key: " + testPEM} {
		one := m.Mask(in)
		if two := m.Mask(one); two != one {
			t.Errorf("Mask twice of %q: got %q, want %q", in, two, one)
		}
	}
}

func TestSecretMasker_Mask_FiveSecretsLeaveNoTrace(t *testing.T) {
	secrets := []string{"MIIEvAIBADANBgkqhkiG9w0BAQEFAASC", testAWS, testJWT, "r4nd0mB34r3rT0k3n", "hunter2hunter2"}
	in := "-----BEGIN PRIVATE KEY-----\n" + secrets[0] + "\n-----END PRIVATE KEY-----\n" + // hygiene:synthetic-test-fixture
		"aws " + secrets[1] + "\njwt " + secrets[2] + "\nBearer " + secrets[3] + "\npassword=" + secrets[4] + "\nplain text stays\n"
	out := NewSecretMasker().Mask(in)
	for _, s := range secrets {
		for i := 0; i+8 <= len(s); i++ {
			if strings.Contains(out, s[i:i+8]) {
				t.Fatalf("the output keeps a part %q of secret %q:\n%s", s[i:i+8], s, out)
			}
		}
	}
	if !strings.Contains(out, "plain text stays") || strings.Count(out, "[MASKED]") != 5 {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func TestSecretMasker_Mask_LinearTime200KB(t *testing.T) {
	corpus := mixedCorpus(200 * 1024)
	start := time.Now()
	out := NewSecretMasker().Mask(corpus)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("masking %d bytes took %v, the limit is 1 s", len(corpus), elapsed)
	}
	if strings.Contains(out, "hunter2") || strings.Contains(out, testAWS) {
		t.Fatal("the masked 200 KB text still holds a secret")
	}
}

// hostileLimit is loose on purpose: every line of these 64 KB texts holds a secret, and the race detector is on.
// The test shows that no input makes the time grow past a small multiple of the size.
const hostileLimit = 5 * time.Second

func TestSecretMasker_Mask_HostileInputStaysFast(t *testing.T) {
	units := map[string]string{
		"begin lines":  "-----BEGIN PRIVATE KEY-----\n", // hygiene:synthetic-test-fixture
		"jwt starts":   "eyJa.eyJb\n",
		"key words":    "password: x\n",
		"bearer words": "Bearer \n",
		"quote opens":  "token=\"a b\n",
	}
	m := NewSecretMasker()
	for name, u := range units {
		in := strings.Repeat(u, 64*1024/len(u))
		start := time.Now()
		m.Mask(in)
		if elapsed := time.Since(start); elapsed > hostileLimit {
			t.Errorf("%s: masking %d bytes took %v, the limit is %v", name, len(in), elapsed, hostileLimit)
		}
	}
}

// mixedCorpus builds about size bytes of prose and code with one secret line in every ten blocks.
func mixedCorpus(size int) string {
	block := "Normal prose about the build system and the docs.\nfunc add(a, b int) int { return a + b }\nuser=alice host=example.org\n"
	secretLines := []string{
		"password=hunter2\n", "\"api_key\": \"abc123\"\n", "id " + testAWS + "\n", "jwt " + testJWT + "\n",
		"Authorization: Bearer abc123def\n", "token: tok-1\n", testPEM + "\n",
	}
	var sb strings.Builder
	for i := 0; sb.Len() < size; i++ {
		sb.WriteString(block)
		if i%10 == 9 {
			sb.WriteString(secretLines[(i/10)%len(secretLines)])
		}
	}
	return sb.String()
}
