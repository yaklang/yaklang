package payloads

//go:generate gzip-embed -cache --base . --source ./behinder/static --source ./yakshell/static --source ./yakshell/encrypt --source ./godzilla/static --gz payloads.xor --xor-key yaklang-payload-v1 --no-embed
