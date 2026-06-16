package app

import (
	"github.com/cssbruno/gowdk"
	authaddon "github.com/cssbruno/gowdk/addons/auth"
	"github.com/cssbruno/gowdk/addons/contracts"
	"github.com/cssbruno/gowdk/addons/realtime"
	"github.com/cssbruno/gowdk/addons/ssr"
	"github.com/cssbruno/gowdk/addons/tailwind"
)

var Config = gowdk.Config{
	AppName: "FlowBoard",
	Source:  gowdk.SourceConfig{Include: []string{"src/**/*.gwdk"}},
	Env: gowdk.EnvConfig{
		Secrets: []gowdk.SecretEnv{
			{Name: "GOWDK_AUTH_SESSION_SECRET", Required: true, MinBytes: 32},
			{Name: "GOWDK_CSRF_SECRET", Required: true, MinBytes: 32},
		},
	},
	Build: gowdk.BuildConfig{
		// Insecure CSRF/session cookies for local HTTP dev; production is HTTPS.
		CSRF: gowdk.CSRFConfig{Insecure: true},
		Targets: []gowdk.BuildTargetConfig{
			{Name: "site", App: ".gowdk/site", Binary: "bin/site"},
		},
	},
	CSS: gowdk.CSSConfig{
		Include: []string{"styles/**/*.css"},
		Default: []string{"global"},
	},
	Addons: []gowdk.Addon{
		ssr.Addon(),
		contracts.Addon(),
		realtime.Addon(),
		authaddon.Addon(),
		tailwind.Addon(tailwind.Options{Input: "tailwind.css", Minify: true}),
	},
}
