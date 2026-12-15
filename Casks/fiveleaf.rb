cask "fiveleaf" do
  arch arm: "arm64", intel: "amd64"

  version "0.1.5"
  sha256 arm:   "dead2faddef23b47efdb07929af95f44142c91ec2045546968f9c2cacf15dbfc",
         intel: "30f0b98694f427031a6de07ce775decdd0dae4f781d0e2d92f09cb33a41045ef"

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
