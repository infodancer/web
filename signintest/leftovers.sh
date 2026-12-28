# Args: tenant provider-config admin-url
set -euo pipefail
token=$(grep -E '^[[:space:]]*admin_token' "$2" | sed -E 's/^[^=]*= *"?([^"]*)"?.*/\1/')
curl -fsS -K <(printf 'header = "Authorization: Bearer %s"\n' "$token") "$3/admin/tenants/$1/users" |
  python3 -I -c 'import json,sys,re
for u in json.load(sys.stdin):
    if re.fullmatch(r"@ADDRESS@", u.get("email","")):
        print(u["email"])'
