package exchange

import "testing"

func TestUsableCredentialRejectsEmptySecrets(t *testing.T) {
	cases := []struct {
		name       string
		credential Credential
		wantErr    bool
	}{
		{
			name:       "usable",
			credential: Credential{APIKey: "key", APISecret: "secret"},
			wantErr:    false,
		},
		{
			name:       "empty key",
			credential: Credential{APIKey: "", APISecret: "secret"},
			wantErr:    true,
		},
		{
			name:       "empty secret",
			credential: Credential{APIKey: "key", APISecret: ""},
			wantErr:    true,
		},
		{
			name:       "both empty",
			credential: Credential{},
			wantErr:    true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := usableCredential(tc.credential)
			if tc.wantErr && err == nil {
				t.Fatal("expected an error for an unusable credential")
			}

			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
