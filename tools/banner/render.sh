#!/bin/sh
# Renders the README banner and the GitHub social preview image (1280x640) from the HTML files here.
# Needs Chrome or Chromium. The social preview has to be uploaded by hand: Settings > General > Social preview.
set -e
cd "$(dirname "$0")"
CHROME=${CHROME:-google-chrome}
shot() { "$CHROME" --headless=new --disable-gpu --hide-scrollbars --no-sandbox --force-device-scale-factor=1 --window-size="$2" --screenshot="$(pwd)/../../assets/$3" "file://$(pwd)/$1" >/dev/null 2>&1; }
shot social.html 1280,640 social-preview.png
shot readme-banner.html 1280,280 banner.png
echo "wrote assets/social-preview.png and assets/banner.png"
