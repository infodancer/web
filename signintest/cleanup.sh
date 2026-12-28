# Args: email tenant provider-config admin-url N delete-command(N words) container...
set -euo pipefail
email="$1"; tenant="$2"; config="$3"; admin="$4"; n="$5"; shift 5
printf '%s\n' "$email" | grep -Exq '@ADDRESS@' || { echo "refused: $email"; exit 3; }
delete=("${@:1:n}"); shift "$n"

# The admin token goes to curl through a file descriptor, not its arguments,
# which any user on the host can list.
token=$(grep -E '^[[:space:]]*admin_token' "$config" | sed -E 's/^[^=]*= *"?([^"]*)"?.*/\1/')
api() { curl -sS -K <(printf 'header = "Authorization: Bearer %s"\n' "$token") "$@"; }

uid=$(api -f "$admin/admin/tenants/$tenant/users" | python3 -I -c 'import json,sys
want=sys.argv[1]
print(next((u["id"] for u in json.load(sys.stdin) if u.get("email")==want), ""))' "$email")
if [ -n "$uid" ]; then
  code=$(api -o /dev/null -w '%{http_code}' -X DELETE "$admin/admin/tenants/$tenant/users/$uid")
  [ "$code" = 204 ] || { echo "provider: delete failed (http $code)"; exit 4; }
  echo "provider: deleted user $uid"
else
  echo "provider: no such user"
fi

for c in "$@"; do
  rc=0
  docker exec "$c" "${delete[@]}" "$email" </dev/null >/dev/null 2>&1 || rc=$?
  case "$rc" in
    0) echo "$c: deleted" ;;
    3) echo "$c: no such user" ;;
    *) echo "$c: delete failed (status $rc)"; exit 5 ;;
  esac
done
