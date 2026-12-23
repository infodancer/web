module github.com/infodancer/web/faq

go 1.26.6

require (
	github.com/infodancer/ui v0.4.6
	github.com/infodancer/web/account v0.1.0
	github.com/jackc/pgx/v5 v5.11.0
	github.com/microcosm-cc/bluemonday v1.0.27
	github.com/pressly/goose/v3 v3.28.0
	github.com/stretchr/testify v1.12.1
	github.com/yuin/goldmark v1.8.2
	golang.org/x/text v0.44.0
)

require go.yaml.in/yaml/v3 v3.0.5 // indirect

require (
	github.com/aymerick/douceur v0.2.0 // indirect
	github.com/gorilla/css v1.0.1 // indirect
	github.com/infodancer/authz v0.2.0
	github.com/infodancer/web/httpsec v0.1.0
	github.com/infodancer/web/pgtest v0.1.0
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.2 // indirect
	github.com/mfridman/interpolate v0.0.2 // indirect
	github.com/sethvargo/go-retry v0.4.0 // indirect
	go.uber.org/multierr v1.11.0 // indirect
	golang.org/x/net v0.58.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
)

replace github.com/infodancer/web/pgtest => ../pgtest

replace github.com/infodancer/web/httpsec => ../httpsec
