// Host harness: runs the built plugin.wasm inside universal-till's REAL wazero
// runtime (WasmRuntime.HandleEvent, the real tcp_* host functions, the real
// manifest parser, permission grants and setting-bound tcp grant) against the
// simulator over loopback.
//
// It is a separate module on purpose: the plugin itself has no dependencies.
// The module path sits under github.com/universaltill/universal-till/ only so
// that Go lets it import that repo's internal/ packages (the internal rule is
// path-based). universal-till is used read-only through the replace below; it
// is not modified. The repo must be checked out next to this one:
//
//	cd harness && go test ./... -count=1
module github.com/universaltill/universal-till/zvtharness

go 1.27.5

require (
	github.com/universaltill/universal-till v0.0.0
	github.com/universaltill/ut-plugin-payment-zvt v0.0.0
)

require (
	github.com/dustin/go-humanize v1.0.1 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.0.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	github.com/richardlehane/mscfb v1.0.9 // indirect
	github.com/richardlehane/msoleps v1.0.6 // indirect
	github.com/tetratelabs/wazero v1.12.0 // indirect
	github.com/tiendc/go-deepcopy v1.7.2 // indirect
	github.com/universaltill/universal-till/catimport v0.0.0 // indirect
	github.com/universaltill/universal-till/reportspec v0.0.0 // indirect
	github.com/xuri/efp v0.0.3-0.20260924042702-217b81952dec // indirect
	github.com/xuri/excelize/v2 v2.11.1 // indirect
	github.com/xuri/nfp v0.0.2-0.20250530014748-2ddeb826f9a9 // indirect
	golang.org/x/crypto v0.61.0 // indirect
	golang.org/x/image v0.45.0 // indirect
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	modernc.org/libc v1.75.6 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
	modernc.org/sqlite v1.58.0 // indirect
)

replace github.com/universaltill/ut-plugin-payment-zvt => ../

replace github.com/universaltill/universal-till => ../../universal-till

// replace is not transitive: the same ones universal-till's own go.mod carries.
replace github.com/universaltill/universal-till/sdk/plugin => ../../universal-till/sdk/plugin

replace github.com/universaltill/universal-till/catimport => ../../universal-till/catimport

replace github.com/universaltill/universal-till/reportspec => ../../universal-till/reportspec

replace github.com/webview/webview_go => ../../universal-till/internal/thirdparty/webview_go

replace modernc.org/libc => github.com/universaltill/modernc-libc v1.75.6-ut.2
