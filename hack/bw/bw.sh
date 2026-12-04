function bw-ensure-login {
    if ! bw login --check &>/dev/null; then
        bw config server https://vault.bitwarden.eu || return
        bw login --method 0 danilo.gemoli@gmail.com >/dev/null
    fi
}
export -f bw-ensure-login

function bw-tui (
    bw-ensure-login || return
    bw sync >/dev/null || return
    
    trap 'bw lock >/dev/null' EXIT
    trap 'exit 129' HUP

    local session
    session="$(bw unlock --raw)" || return
    local items list_ec=0
    items="$(BW_SESSION="$session" bw list items)" || list_ec=$?
    bw lock || return
    trap - EXIT HUP
    
    if [[ $list_ec -ne 0 ]]; then
        return $list_ec
    fi

    items=$(printf '%s\n' "$items" | jq -r '.[]|.name + "\n" + .notes + "---"') || return
    local vim_banner='COMMANDS\nq: Quit\ns: Search\n'
    {
        echo -e "$vim_banner"
        if [[ -n $items ]]; then
            printf '%s\n' "$items"
        fi
    } | vim -Nn -u NONE -i NONE -M \
        -S "$repo_danilogemoli_miscellanea/config/vim/bw-search.vim" \
        -S "$repo_danilogemoli_miscellanea/config/vim/bw-clipboard.vim" \
        -c 'set number nobackup nowritebackup noundofile' \
        -c 'noremap q :q!<CR>' \
        -c 'noremap s :XSearch<CR>' -
)
export -f bw-tui

function bw-work {
    BITWARDENCLI_APPDATA_DIR="$HOME/.config/Bitwarden CLI-work" bw "$@"
}
export -f bw-work

function bw-work-ensure-login {
    local user="$1"
    local password="$2"
    if ! bw-work login --check &>/dev/null; then
        bw-work login --method 0 --passwordfile <(printf '%s' "$password") "$user" >/dev/null
    fi
}
export -f bw-work-ensure-login

function bw-work-credentials {
    local rh_bw_item_id rh_bw_item user_line user password_line password
    rh_bw_item_id='a7711cb6-129e-427c-91ce-b48b00faf622'
    rh_bw_item="$(bw get item "$rh_bw_item_id")" || {
        printf '%s\n' "Could not retrieve item '$rh_bw_item_id'" >&2
        return 1
    }
    rh_bw_item="$(jq -r .notes <<<"$rh_bw_item")" || return

    user_line=$(grep -m1 '^user: ' <<<"$rh_bw_item")
    user=${user_line#user: }

    password_line=$(grep -m1 '^password: ' <<<"$rh_bw_item")
    password=${password_line#password: }

    if [[ -z "$user" || -z "$password" ]]; then
        printf '%s\n' "Could not find user or password in item '$rh_bw_item_id'" >&2
        return 1
    fi

    printf '%s\n%s\n' "$user" "$password"
}
export -f bw-work-credentials

function bw-work-session (
    local session credentials user password
    credentials="$(bw-work-credentials)" || return
    {
        IFS= read -r user
        IFS= read -r password
    } < <(printf '%s\n' "$credentials")
    unset credentials

    bw-work-ensure-login "$user" "$password" || return
    bw-work sync >/dev/null || return

    trap 'bw-work lock >/dev/null' EXIT
    trap 'exit 129' HUP
    session="$(bw-work unlock --raw --passwordfile <(printf '%s' "$password"))" || {
        printf '%s\n' 'Failed to unlock' >&2
        return 1
    }
    trap - EXIT HUP
    unset password
    printf '%s\n' "$session"
)
export -f bw-work-session

function bw-work-tui (
    local s
    s=$(bw-work-session) || return

    trap 'bw-work lock >/dev/null' EXIT
    trap 'exit 129' HUP

    local items
    items=$(BW_SESSION="$s" bw-work list items) || return
    items=$(printf '%s\n' "$items" | yq -P '[.[] | select(has("notes")) | .notes style = "literal"]') || return

    local vim_banner='COMMANDS\nq: Quit\ns: Search\n\nWHEN THE CURSOR IS ON THE ITEM ID\n<leader>A: Download attachments\n<leader>T: Generate a totp and copy it into the clipboard\n\n!!! EXIT VIM CLEANLY TO LOCK AGAIN !!!\n'

    { echo -e "$vim_banner"; printf '%s\n' "$items"; } \
    | BITWARDENCLI_APPDATA_DIR="$HOME/.config/Bitwarden CLI-work" BW_SESSION="$s" vim -Nn -u NONE -i NONE -M \
        -S "$repo_danilogemoli_miscellanea/config/vim/bw-search.vim" \
        -S "$repo_danilogemoli_miscellanea/config/vim/bw-clipboard.vim" \
        -c 'let mapleader = "-" | syntax enable | setfiletype yaml' \
        -c 'nnoremap <leader>A "zyiW:execute "!bw-session-download attachments " . shellescape(@z, 1)<CR>' \
        -c 'nnoremap <leader>T "zyiW:execute "!bw-session-download totp " . shellescape(@z, 1)<CR>' \
        -c 'set number nobackup nowritebackup noundofile' \
        -c 'noremap q :q!<CR>' \
        -c 'noremap s :XSearch<CR>' \
        -
)
export -f bw-work-tui

function bw-session-download {
    local obj_type="${1:-}"
    local item_id="${2:-}"

    if [[ $# -ne 2 || -z "$item_id" ]]; then
        echo "Usage: bw-session-download {attachments|totp} <item-id>" >&2
        return 1
    fi

    case "$obj_type" in
        attachments)
            local item item_name output_dir attachment_id

            item=$(bw get item "$item_id") || {
                echo "Could not retrieve item '$item_id'" >&2
                return 1
            }

            item_name=$(jq -r '.name' <<< "$item") || return

            # Keep the item name within a single directory.
            item_name="${item_name//\//_}"
            case "$item_name" in
                ""|"."|"..") item_name="$item_id" ;;
            esac

            output_dir="$PWD/$item_name"
            mkdir -p -- "$output_dir" || return

            while IFS= read -r attachment_id; do
                # A trailing slash makes bw use the original attachment filename.
                bw get attachment "$attachment_id" \
                    --itemid "$item_id" \
                    --output "$output_dir/" || return
            done < <(jq -r '.attachments[]?.id' <<< "$item")
            ;;
        totp)
            local code
            code=$(bw get totp "$item_id") || {
                echo "Failed to generate the totp code" >&2
                return 1
            }
            # wl-copy spools stdin under TMPDIR; keep the code on shared memory.
            printf '%s' "$code" | TMPDIR=/dev/shm wl-copy --sensitive || return
            printf '%s\n' 'Code copied into the clipboard'
            ;;
        *)
            echo "Unsupported type: $obj_type" >&2
            return 1
            ;;
    esac
}
export -f bw-session-download
