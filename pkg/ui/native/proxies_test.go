package native

import (
	"testing"

	"github.com/BGLuis/slime-rpg/pkg/i18n"
	"github.com/BGLuis/slime-rpg/pkg/provider"
	"github.com/BGLuis/slime-rpg/pkg/ui/session"
)

func TestProxyDefaultFollowsEnvironment(t *testing.T) {
	tests := []struct {
		name         string
		use, disable string
		toggle, want bool
	}{
		{name: "sem variáveis começa ligado", want: true},
		{name: "USE_PROXY_POOL=false começa desligado", use: "false"},
		{name: "DISABLE_PROXY_POOL=true começa desligado", disable: "true"},
		{name: "o usuário pode desmarcar", toggle: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("USE_PROXY_POOL", tt.use)
			t.Setenv("DISABLE_PROXY_POOL", tt.disable)
			h := newHarness(t)
			var got session.ProviderParams
			h.app.newProvider = func(p session.ProviderParams) (provider.Provider, error) {
				got = p
				return h.prov, nil
			}
			root, _ := writeGame(t)
			h.configure(root)
			if tt.toggle {
				h.click(i18n.T("ui_use_proxies"))
			}
			h.click(i18n.T("ui_btn_translate"))
			h.waitFor("fim do job", func() bool { return h.app.finished })
			if got.ID != "google" || got.Proxies != tt.want {
				t.Errorf("fábrica recebeu %+v, quer Proxies=%v", got, tt.want)
			}
		})
	}
}
