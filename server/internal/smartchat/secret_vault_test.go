package smartchat

import (
	"strings"
	"testing"
)

func TestRedactAndVaultSecrets(t *testing.T) {
	input := "测试库地址 mysql://root:SuperPass99@10.0.0.5:3306/app，管理员密码：MyAdmin#2026，API Key: sk-proj1234567890abcdefghij"
	redacted, keys := RedactAndVaultSecrets(nil, 1, 1, 1, input)
	if len(keys) != 3 {
		t.Fatalf("expected 3 vaulted secrets, got %d (%v)", len(keys), keys)
	}
	for _, secret := range []string{"SuperPass99", "MyAdmin#2026", "sk-proj1234567890abcdefghij"} {
		if strings.Contains(redacted, secret) {
			t.Fatalf("plaintext secret %q leaked in: %s", secret, redacted)
		}
	}
	for _, k := range keys {
		if !strings.Contains(redacted, "{{ENV:"+k+"}}") {
			t.Fatalf("missing placeholder for %s in: %s", k, redacted)
		}
	}

	clean := "这是一个普通需求讨论，没有任何密码。"
	out2, keys2 := RedactAndVaultSecrets(nil, 1, 1, 1, clean)
	if len(keys2) != 0 || out2 != clean {
		t.Fatalf("unexpected redaction on clean text: %v %q", keys2, out2)
	}
}
