function openchamber-restart() { 
    if ! $(openchamber status | grep -q stopped); then
        openchamber stop
    fi

    if ! $(opencode service status | grep -q stopped); then
        opencode service stop
    fi
    
    opencode service start
    opencode reload
    OPENCODE_SKIP_START=true OPENCODE_HOST=http://127.0.0.1:4096 OPENCODE_PASSWORD=opencode openchamber
}
export -f openchamber-restart