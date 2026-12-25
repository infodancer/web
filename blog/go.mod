module github.com/infodancer/web/blog

go 1.26.6

require (
	github.com/infodancer/authz v0.2.0
	github.com/infodancer/ui v0.6.0
	github.com/infodancer/ui/markdown v0.2.1
	github.com/infodancer/ui/mdedit v0.2.4
	github.com/infodancer/web/account v0.1.0
	github.com/infodancer/web/media v0.1.3
	github.com/infodancer/web/pgtest v0.1.0
	github.com/jackc/pgx/v5 v5.13.0
	github.com/pressly/goose/v3 v3.28.0
	golang.org/x/text v0.44.0
)

require (
	github.com/HugoSmits86/nativewebp v1.3.0 // indirect
	github.com/aymerick/douceur v0.2.0 // indirect
	github.com/gorilla/css v1.0.1 // indirect
	github.com/infodancer/web/httpsec v0.1.0
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.3 // indirect
	github.com/mfridman/interpolate v0.0.2 // indirect
	github.com/microcosm-cc/bluemonday v1.0.27 // indirect
	github.com/sethvargo/go-retry v0.4.0 // indirect
	github.com/yuin/goldmark v1.8.2 // indirect
	go.uber.org/multierr v1.11.0 // indirect
	golang.org/x/image v0.45.0 // indirect
	golang.org/x/net v0.62.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
)

replace github.com/infodancer/web/media => ../media

replace github.com/infodancer/web/httpsec => ../httpsec
