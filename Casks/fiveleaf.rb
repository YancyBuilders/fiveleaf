cask "fiveleaf" do
  arch arm: "arm64", intel: "amd64"

  version "0.1.7"
  sha256 arm:   "18428807b393d90f7a011959659ca3e1fd69bdf0350e8c8a913a6b23bf7cfe54",
         intel: "b7616cc4d54f89f6104829c51aff55c242542111d88930e779da45baca0cfe6a"

  url "https://github.com/YancyBuilders/fiveleaf/releases/download/v#{version}/fiveleaf-#{version}-#{arch}.dmg"
  name "FiveLeaf"
  desc "Small, fast code editor"
  homepage "https://github.com/YancyBuilders/fiveleaf"

  depends_on macos: :ventura

  app "FiveLeaf.app"
  command_wrapper "ff", content: <<~SH
    #!/bin/sh
    # Managed by Homebrew; use brew uninstall --cask fiveleaf to remove it.
    app=#{(appdir/"FiveLeaf.app/Contents/MacOS/FiveLeaf").to_s.shellescape}
    [ -x "$app" ] || { echo "ff: FiveLeaf.app is not found" >&2; exit 1; }
    FIVELEAF_CLI=1 exec "$app" "$@"
  SH
end
