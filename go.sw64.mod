// Build-only modfile for linux/sw64 (Sunway). Do NOT use it for normal builds.
//
// sw64 uses a syscall ABI derived from Alpha/OSF, which none of the modules
// replaced below support upstream, so it needs path-preserving forks.
//
// Usage (the -modfile flag is required):
//   GOTOOLCHAIN=local CGO_ENABLED=1 CGO_LDFLAGS=-ldbus-1 //   GOFLAGS=-modfile=go.sw64.mod //   go build -tags gzip_embed -o yak common/yak/cmd/yak.go
//
// Root go.mod/go.sum stay upstream-compatible on purpose: adding these replaces
// there would make every platform compile the sw64 source files.
//
// Keep this file in sync with go.mod (see docs/sw64-build.md).
// NOTE: linux/sw64 (Sunway) builds must use "-modfile=go.sw64.mod"; see docs/sw64-build.md.
module github.com/yaklang/yaklang

go 1.22.12

replace github.com/yaklang/yaklang v0.0.0 => ./

// Local branch development override; remove and pin to the tagged release once yaklang/shark is tagged.
replace github.com/yaklang/shark => ../shark

// Use the locally forked go-sqlite3 (FTS5 enabled by default) without rewriting imports.
replace github.com/mattn/go-sqlite3 => github.com/yaklang/go-sqlite3 v0.0.2

require (
	github.com/BurntSushi/toml v1.5.0
	github.com/DataDog/mmh3 v0.0.0-20210722141835-012dc69a9e49
	github.com/Microsoft/go-winio v0.6.1
	github.com/PuerkitoBio/goquery v1.6.0
	github.com/aliyun/aliyun-oss-go-sdk v2.2.7+incompatible
	github.com/andybalholm/brotli v1.0.6
	github.com/antchfx/xmlquery v1.3.1
	github.com/antchfx/xpath v1.3.6
	github.com/bcicen/jstream v0.0.0-20190220045926-16c1f8af81c2
	github.com/beevik/etree v1.5.0
	github.com/chzyer/readline v1.5.1
	github.com/cilium/ebpf v0.17.3
	github.com/cloudflare/circl v1.5.0
	github.com/coreos/go-systemd/v22 v22.5.0
	github.com/corpix/uarand v0.2.0
	github.com/cpuguy83/go-md2man/v2 v2.0.7
	github.com/dave/jennifer v1.4.1
	github.com/davecgh/go-spew v1.1.1
	github.com/deckarep/golang-set/v2 v2.7.0
	github.com/denisbrodbeck/machineid v1.0.1
	github.com/dgrijalva/jwt-go v3.2.0+incompatible
	github.com/dgryski/go-farm v0.0.0-20200201041132-a6ae2369ad13
	github.com/elastic/go-libaudit/v2 v2.6.2
	github.com/emersion/go-message v0.18.0
	github.com/fsnotify/fsnotify v1.4.9
	github.com/go-git/go-billy/v5 v5.6.0
	github.com/go-git/go-git/v5 v5.13.0
	github.com/go-ldap/ldap v3.0.3+incompatible
	github.com/go-rod/rod v0.116.2
	github.com/go-sql-driver/mysql v1.7.1
	github.com/go-viper/mapstructure/v2 v2.4.0
	github.com/gobwas/glob v0.2.3
	github.com/golang/groupcache v0.0.0-20210331224755-41bb18bfe9da
	github.com/golang/protobuf v1.5.4
	github.com/golang/snappy v0.0.4
	github.com/google/btree v1.0.0
	github.com/google/go-dap v0.10.0
	github.com/google/pprof v0.0.0-20240727154555-813a5fbdbec8
	github.com/google/uuid v1.6.0
	github.com/gopacket/gopacket v1.3.1
	github.com/gorilla/mux v1.7.4
	github.com/gorilla/websocket v1.4.2
	github.com/gosnmp/gosnmp v1.35.0
	github.com/h2non/filetype v1.1.3
	github.com/hashicorp/go-version v1.6.0
	github.com/hpcloud/tail v1.0.0
	github.com/icza/bitio v1.1.0 // indirect
	github.com/itchyny/gojq v0.12.8
	github.com/jellydator/ttlcache/v3 v3.3.0
	github.com/jinzhu/copier v0.0.0-20190625015134-976e0346caa8
	github.com/jlaffaye/ftp v0.0.0-20210307004419-5d4190119067
	github.com/kataras/golog v0.0.10
	github.com/kataras/pio v0.0.2
	github.com/kevinburke/ssh_config v1.2.0
	github.com/klauspost/compress v1.17.9
	github.com/lib/pq v1.12.3
	github.com/lor00x/goldap v0.0.0-20180618054307-a546dffdd1a3
	github.com/lunixbochs/struc v0.0.0-20200707160740-784aaebc1d40
	github.com/mailru/easyjson v0.9.0
	github.com/mattn/go-sqlite3 v1.14.48
	github.com/mdlayher/arp v0.0.0-20191213142603-f72070a231fc
	github.com/mdlayher/netlink v1.7.2
	github.com/mfonda/simhash v0.0.0-20151007195837-79f94a1100d6
	github.com/miekg/dns v1.1.50
	github.com/mohae/deepcopy v0.0.0-20170929034955-c48cc78d4826
	github.com/oklog/ulid v1.3.1
	github.com/olekukonko/tablewriter v0.0.5
	github.com/oschwald/maxminddb-golang v1.7.0
	github.com/pkg/errors v0.9.1
	github.com/pkg/sftp v1.11.0
	github.com/projectdiscovery/gostruct v0.0.0-20230520110439-bbdedaae3c35
	github.com/quic-go/quic-go v0.49.1
	github.com/rabbitmq/amqp091-go v1.9.0
	github.com/saintfish/chardet v0.0.0-20120816061221-3af4cd4741ca
	github.com/samber/lo v1.38.1
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.1
	github.com/segmentio/ksuid v1.0.4
	github.com/shirou/gopsutil/v4 v4.25.2
	github.com/stacktitan/smb v0.0.0-20190531122847-da9a425dceb8
	github.com/stretchr/testify v1.11.1
	github.com/teambition/rrule-go v1.8.2
	github.com/tidwall/gjson v1.14.4
	github.com/tidwall/sjson v1.2.5
	github.com/twmb/murmur3 v1.1.6
	github.com/valyala/bytebufferpool v1.0.0
	github.com/vjeantet/grok v1.0.0
	github.com/xdg-go/pbkdf2 v1.0.0
	github.com/xdg-go/scram v1.1.2
	github.com/xdg-go/stringprep v1.0.4
	github.com/xuri/excelize/v2 v2.9.0
	github.com/yaklang/fastgocaptcha v1.1.0
	github.com/yaklang/go-llvm v0.0.0-20261117100009-9cebf763572c
	// Yaklang's maintained hard fork combines goja and goja_nodejs in one Go 1.22 module.
	github.com/yaklang/goja v0.1.0
	github.com/yaklang/gorm v1.9.18-0.20261027075104-00c777df9a43
	github.com/yaklang/javajive v1.3.1
	github.com/yaklang/pcap v1.0.7-0.20261013042911-fa4332334a4a
	github.com/ysmood/gson v0.7.3
	github.com/ysmood/leakless v0.9.0
	go.uber.org/atomic v1.7.0
	golang.org/x/crypto v0.33.0
	golang.org/x/exp v0.0.0-20240719175910-8a7402abbf56
	golang.org/x/image v0.18.0
	golang.org/x/mod v0.19.0 // indirect
	golang.org/x/net v0.35.0
	golang.org/x/sync v0.11.0
	golang.org/x/sys v0.30.0
	golang.org/x/term v0.29.0
	golang.org/x/text v0.22.0
	golang.org/x/time v0.5.0
	google.golang.org/grpc v1.69.4
	google.golang.org/protobuf v1.36.6
	gopkg.in/gomail.v2 v2.0.0-20160411212932-81ebce5c23df
	gopkg.in/natefinch/lumberjack.v2 v2.0.0
	gopkg.in/yaml.v3 v3.0.1
	gotest.tools/v3 v3.5.0
	rsc.io/qr v0.2.0
)

require (
	github.com/elastic/go-licenser v0.4.1 // indirect
	github.com/kballard/go-shellquote v0.0.0-20180428030007-95032a82bc51 // indirect
	github.com/vishvananda/netlink v1.1.1-0.20211118161826-650dca95af54 // indirect
	go.opentelemetry.io/otel/sdk v1.32.0 // indirect
	mvdan.cc/sh/v3 v3.10.0
)

require (
	dario.cat/mergo v1.0.0 // indirect
	github.com/ProtonMail/go-crypto v1.1.3 // indirect
	github.com/VillanCh/go-pcre2-lite v0.3.1
	github.com/andybalholm/cascadia v1.1.0 // indirect
	github.com/creack/pty v1.1.23
	github.com/cyphar/filepath-securejoin v0.2.5 // indirect
	github.com/dop251/base64dec v0.0.0-20231022112746-c6c9f9a96217 // indirect
	github.com/ebitengine/purego v0.9.1 // indirect
	github.com/emersion/go-textwrapper v0.0.0-20200911093747-65d896831594 // indirect
	github.com/emirpasic/gods v1.18.1 // indirect
	github.com/go-git/gcfg v1.5.1-0.20230307220236-3a3c6141e376 // indirect
	github.com/go-ole/go-ole v1.2.6 // indirect
	github.com/go-sourcemap/sourcemap v2.1.4+incompatible // indirect
	github.com/go-task/slim-sprig v0.0.0-20230315185526-52ccab3ef572 // indirect
	github.com/google/go-cmp v0.7.0 // indirect
	github.com/itchyny/timefmt-go v0.1.3 // indirect
	github.com/jbenet/go-context v0.0.0-20150711004518-d14ea06fba99 // indirect
	github.com/jinzhu/inflection v1.0.0 // indirect
	github.com/josharian/intern v1.0.0 // indirect
	github.com/josharian/native v1.1.0 // indirect
	github.com/kr/fs v0.1.0 // indirect
	github.com/lufia/plan9stats v0.0.0-20211012122336-39d0f177ccd0 // indirect
	github.com/mattn/go-runewidth v0.0.13
	github.com/mdlayher/ethernet v0.0.0-20190606142754-0394541c37b7 // indirect
	github.com/mdlayher/raw v0.0.0-20191009151244-50f2db8cc065 // indirect
	github.com/mdlayher/socket v0.5.1 // indirect
	github.com/onsi/ginkgo/v2 v2.9.5 // indirect
	github.com/pjbgf/sha1cd v0.3.0 // indirect
	github.com/pmezard/go-difflib v1.0.0 // indirect
	github.com/power-devops/perfstat v0.0.0-20210106213030-5aafc221ea8c // indirect
	github.com/quic-go/qpack v0.5.1 // indirect
	github.com/richardlehane/mscfb v1.0.4 // indirect
	github.com/richardlehane/msoleps v1.0.4 // indirect
	github.com/rivo/uniseg v0.2.0 // indirect
	github.com/russross/blackfriday/v2 v2.1.0 // indirect
	github.com/sergi/go-diff v1.3.2-0.20230802210424-5b0b94c5c0d3 // indirect
	github.com/skeema/knownhosts v1.3.0 // indirect
	github.com/tidwall/match v1.1.1 // indirect
	github.com/tidwall/pretty v1.2.0 // indirect
	github.com/tklauser/go-sysconf v0.3.12 // indirect
	github.com/tklauser/numcpus v0.6.1 // indirect
	github.com/xanzy/ssh-agent v0.3.3 // indirect
	github.com/xuri/efp v0.0.0-20240408161823-9ad904a10d6d // indirect
	github.com/xuri/nfp v0.0.0-20240318013403-ab9948c2c4a7 // indirect
	github.com/yaklang/antlr/v4 v4.2.0
	github.com/yaklang/go-llvm/native/darwin-arm64 v0.0.0-20261117094941-9e799b8110e1 // indirect
	github.com/yaklang/go-llvm/native/linux-amd64 v0.0.0-20261117093357-b6b843bac29d // indirect
	github.com/yaklang/go-llvm/native/windows-amd64 v0.0.0-20261117093357-b6b843bac29d // indirect
	github.com/yaklang/gorm/dm v0.0.0-20261027074109-c09736ed36a6 // indirect
	github.com/ysmood/fetchup v0.2.3 // indirect
	github.com/ysmood/goob v0.4.0 // indirect
	github.com/ysmood/got v0.40.0 // indirect
	github.com/yusufpapurcu/wmi v1.2.4 // indirect
	go.opentelemetry.io/otel v1.34.0 // indirect
	go.uber.org/mock v0.5.0 // indirect
	golang.org/x/arch v0.11.0
	golang.org/x/tools v0.23.0 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20241015192408-796eee8c2d53 // indirect
	gopkg.in/alexcesaro/quotedprintable.v3 v3.0.0-20150716171945-2caba252f4dc // indirect
	gopkg.in/asn1-ber.v1 v1.0.0-20181015200546-f715ec2f112d // indirect
	gopkg.in/fsnotify.v1 v1.4.7 // indirect
	gopkg.in/tomb.v1 v1.0.0-20141024135613-dd632973f1e7 // indirect
	gopkg.in/warnings.v0 v0.1.2 // indirect
)

require (
	github.com/urfave/cli v1.22.17
	github.com/yaklang/minirehs v0.2.3
	github.com/yaklang/shark v0.0.0-00010101000000-000000000000
)

replace (
	github.com/creack/pty => github.com/yaklang/go-pty v1.1.23-sw64.1
	github.com/josharian/native => github.com/yaklang/go-native v1.1.0-sw64.1
	github.com/tklauser/go-sysconf => github.com/yaklang/go-sysconf v0.3.12-sw64.1
	golang.org/x/net => github.com/yaklang/go-net v0.35.0-sw64.1
	golang.org/x/sys => github.com/yaklang/go-sys v0.30.0-sw64.2
)
