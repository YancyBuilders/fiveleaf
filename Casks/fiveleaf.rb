cask "fiveleaf" do
  arch arm: "arm64", intel: "amd64"

  version "0.1.6"
  sha256 arm:   "65339818daf500e0d5ffa031d3f09dedf4761d954f100ad7ee4e421ae41b4344",
         intel: "038ef94e2c37e34ec88502f3906f5024e600c98ba0429a89ecd8ff206a7c898e"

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
