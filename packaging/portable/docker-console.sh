#!/bin/sh
cd "$(dirname "$0")" || exit 1
./waf docker-console
echo '按回车键关闭窗口'
read -r answer
