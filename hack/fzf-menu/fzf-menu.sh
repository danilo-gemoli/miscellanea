SCRIPT_DIR=$( cd -- "$( dirname -- "${BASH_SOURCE[0]}" )" &> /dev/null && pwd )

display_mgmt_cmd="$SCRIPT_DIR/display-mgmt.sh"

desc=()                        cmds=()

desc+=('Enable display')       cmds+=("$display_mgmt_cmd enable")
desc+=('Disable display')      cmds+=("$display_mgmt_cmd disable")
desc+=('Suspend')              cmds+=('systemctl suspend')
desc+=('Shut Down')            cmds+=('shutdown -P now')

function descriptions() {
    for d in "${desc[@]}"; do
        echo "$d"
    done
}

function run() {
    d="$1"
    for i in ${!desc[@]}; do
        if [ "$d" == "${desc[$i]}" ]; then
            ${cmds[$i]}
        fi
    done
}

selection=$(descriptions | fzf -e --popup=center --layout=reverse --border=rounded --style=full)

if [[ $? -eq 0 && ! -z "$selection" ]]; then
    run "$selection"

    if [[ $? -ne 0 ]]; then
        read -p "command exit code is not zero: $?. Press any key to continue"
        sleep 3s
    fi
fi
