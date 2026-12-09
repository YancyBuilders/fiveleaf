cask "fiveleaf" do
  arch arm: "arm64", intel: "amd64"

  version "0.1.4"
  sha256 arm:   "23b940902d71e0675f1454bb9c08d01e696d63c68b227b03854df45b0f748789",
         intel: "bffd264b24dfef8ea70eeede35cf2b7ff8acd9d99b2e6301ff11d5daca0b6b3d"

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
