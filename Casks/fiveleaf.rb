cask "fiveleaf" do
  arch arm: "arm64", intel: "amd64"

  version "0.1.2"
  sha256 arm:   "9e21f92558366be7ba960dd0a383078a8d1810fc7ee43c3c0243afe6e4a5e948",
         intel: "a7fb441cd36070b239417dc4c3b688c90697d939d5c856818c22cd273693f92e"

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
