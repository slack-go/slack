package slack

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnMuteChat(t *testing.T) {
	for _, tt := range []struct {
		name       string
		muted      string
		channel    string
		wantMuted  string
		wantUpdate bool
	}{
		{"first", "C1,C2,C3", "C1", "C2,C3", true},
		{"middle", "C1,C2,C3", "C2", "C1,C3", true},
		{"last", "C1,C2,C3", "C3", "C1,C2", true},
		{"only", "C1", "C1", "", true},
		{"not muted", "C1,C2", "C3", "C1,C2", false},
		{"none muted", "", "C1", "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			updates := make(chan url.Values, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				muted := tt.muted
				switch r.URL.Path {
				case "/users.prefs.get":
				case "/users.prefs.set":
					if err := r.ParseForm(); err != nil {
						t.Error(err)
						http.Error(w, err.Error(), http.StatusBadRequest)
						return
					}
					updates <- r.PostForm
					muted = r.PostForm.Get("muted_channels")
				default:
					t.Errorf("unexpected request to %s", r.URL.Path)
					http.NotFound(w, r)
					return
				}
				if err := json.NewEncoder(w).Encode(UserPrefsCarrier{
					SlackResponse: SlackResponse{Ok: true},
					UserPrefs:     &UserPrefs{MutedChannels: muted},
				}); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()

			api := New("testing-token", OptionAPIURL(server.URL+"/"))
			response, err := api.UnMuteChat(tt.channel)
			if err != nil {
				t.Fatal(err)
			}
			select {
			case values := <-updates:
				if !tt.wantUpdate {
					t.Fatal("unexpected preferences update for an unmuted channel")
				}
				if !values.Has("muted_channels") || values.Get("muted_channels") != tt.wantMuted {
					t.Errorf("muted_channels = %v, want %q", values["muted_channels"], tt.wantMuted)
				}
				if response == nil || response.UserPrefs == nil || response.UserPrefs.MutedChannels != tt.wantMuted {
					t.Errorf("unexpected preferences response: %+v", response)
				}
			default:
				if tt.wantUpdate {
					t.Fatal("no preferences update sent for a muted channel")
				}
				if response != nil {
					t.Errorf("expected nil response for an unmuted channel, got %+v", response)
				}
			}
		})
	}
}

func TestJSONTime_UnmarshalJSON(t *testing.T) {
	type args struct {
		buf []byte
	}
	tests := []struct {
		name    string
		args    args
		wantTr  JSONTime
		wantErr bool
	}{
		{
			"acceptable int64 timestamp",
			args{[]byte(`1643435556`)},
			JSONTime(1643435556),
			false,
		},
		{
			"acceptable string timestamp",
			args{[]byte(`"1643435556"`)},
			JSONTime(1643435556),
			false,
		},
		{
			"escaped string timestamp",
			args{[]byte(`"\u0031"`)},
			JSONTime(1),
			false,
		},
		{
			"timestamp beyond int32 range",
			args{[]byte(`2147483648`)},
			JSONTime(2147483648),
			false,
		},
		{
			"string timestamp beyond int32 range",
			args{[]byte(`"2147483648"`)},
			JSONTime(2147483648),
			false,
		},
		{
			"timestamp beyond int64 range",
			args{[]byte(`9223372036854775808`)},
			JSONTime(0),
			true,
		},
		{
			"null",
			args{[]byte(`null`)},
			JSONTime(0),
			false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var tr JSONTime
			err := tr.UnmarshalJSON(tt.args.buf)
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tt.wantTr, tr)
		})
	}
}

func TestUserPrefsUnmarshalExpandInlineImages(t *testing.T) {
	// Slack names these prefs expand_inline_imgs and expand_internal_inline_imgs, as in
	// the Node SDK rtm.start response type and the Java SDK rtm.start sample.
	var carrier UserPrefsCarrier
	require.NoError(t, json.Unmarshal([]byte(`{
		"ok": true,
		"prefs": {
			"expand_inline_imgs": true,
			"expand_internal_inline_imgs": true,
			"expand_snippets": true
		}
	}`), &carrier))

	require.NotNil(t, carrier.UserPrefs)
	require.True(t, carrier.UserPrefs.ExpandInlineImages)
	require.True(t, carrier.UserPrefs.ExpandInternalInlineImages)
	require.True(t, carrier.UserPrefs.ExpandSnippets)

	out, err := json.Marshal(carrier.UserPrefs)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"expand_inline_imgs": true,
		"expand_internal_inline_imgs": true,
		"expand_snippets": true
	}`, string(out))
}
