module github.com/infodancer/web/search

go 1.26.6

require (
	github.com/PuerkitoBio/goquery v1.12.0
	github.com/infodancer/ui v0.4.6
	github.com/infodancer/ui/markdown v0.2.0
	github.com/infodancer/web/account v0.1.0
	github.com/jackc/pgx/v5 v5.13.0
	github.com/matthewjhunter/go-embedding v0.6.3
	github.com/pelletier/go-toml/v2 v2.3.1
	github.com/pressly/goose/v3 v3.27.1
	golang.org/x/net v0.62.0
)

require (
	github.com/andybalholm/cascadia v1.3.3 // indirect
	github.com/aymerick/douceur v0.2.0 // indirect
	github.com/davecgh/go-spew v1.1.2-0.20180830191138-d8f796af33cc // indirect
	github.com/gorilla/css v1.0.1 // indirect
	github.com/hashicorp/golang-lru/v2 v2.0.7 // indirect
	github.com/infodancer/web/pgtest v0.1.0
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.3 // indirect
	github.com/mfridman/interpolate v0.0.2 // indirect
	github.com/microcosm-cc/bluemonday v1.0.27 // indirect
	github.com/pmezard/go-difflib v1.0.1-0.20181226105442-5d4384ee4fb2 // indirect
	github.com/sethvargo/go-retry v0.3.0 // indirect
	github.com/yuin/goldmark v1.8.2 // indirect
	go.uber.org/multierr v1.11.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/text v0.44.0 // indirect
)

replace github.com/infodancer/web/pgtest => ../pgtest
