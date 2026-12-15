module netease-music-mygo

go 1.27.5

tool github.com/egoist/mygo/cmd/mygo

require (
	github.com/dhowden/tag v0.0.0-20240417053706-3d75831295e8
	github.com/ebitengine/purego v0.11.3
	github.com/egoist/mygo v0.11.1
	github.com/hajimehoshi/go-mp3 v0.3.4
	github.com/jfreymuth/oggvorbis v1.0.6
	github.com/klauspost/compress v1.21.0
	github.com/llehouerou/go-faad2 v0.3.1
	github.com/mewkiz/flac v1.0.14
	go.senan.xyz/taglib v0.15.1
	golang.org/x/crypto v0.61.0
	golang.org/x/image v0.49.0
	golang.org/x/sys v0.51.0
	golang.org/x/text v0.45.0
	rsc.io/qr v0.2.0
)

require (
	github.com/ProtonMail/go-crypto v1.5.2 // indirect
	github.com/cloudflare/circl v1.6.5 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	github.com/icza/bitio v1.1.0 // indirect
	github.com/mewkiz/pkg v0.0.0-20261125230257-7bcffafe131e // indirect
	github.com/mewpkg/term v0.0.0-20241026122259-37a80af23985 // indirect
	github.com/tetratelabs/wazero v1.12.0 // indirect
	github.com/tphakala/go-aac v0.7.2 // indirect
	github.com/tphakala/simd v1.19.0 // indirect
	github.com/ulikunitz/xz v0.5.18 // indirect
	go.digitalxero.dev/rpm v0.3.4 // indirect
	golang.org/x/net v0.65.0 // indirect
)

// MyGo through e577a4d7 (pre-1.0 UI) with lyric caching, macOS fixes and Linux packaging.
replace github.com/egoist/mygo => github.com/DebuNeko233/mygo v0.10.1-0.20261212120136-79a47b0d0059
