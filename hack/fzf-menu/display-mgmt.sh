#!/bin/bash

# Notes
#
## gdctl
# Check all the available mode (per display) by issuing `gdctl show -mvp`
#
## Ignore Lid status
# Handle this error `Failed to apply configuration: Refusing to activate a closed laptop panel`
# Set `IgnoreLid=true` in /etc/UPower/UPower.conf then restart the service `systemctl restart upower`


action=$1

monitors="$(gdctl show -mvp | grep -F 'Monitor ')"
builtin_monitor=$(grep -i built-in <<<$monitors | awk '{print $2}')
external_monitor=$(grep -iv built-in <<<$monitors | awk '{print $2}')
scale='1.25'

if [ "$action" == "disable" ]; then
    gdctl set --logical-monitor --scale "$scale" -x 0 -y 0 --primary --monitor "$external_monitor" --mode 1920x1200@59.950
elif [ "$action" == "enable" ]; then
    builtin_monitor_x=$(echo "1920 / $scale" | bc)
    gdctl set \
      --logical-monitor --scale "$scale" --x 0 --y 0 --primary --monitor "$external_monitor" --mode 1920x1200@59.950 \
      --logical-monitor --scale "$scale" --x $builtin_monitor_x --y 0 --monitor "$builtin_monitor" --mode 1920x1200@60.002
else
    echo "action $action is not recognized"
    exit 1
fi
