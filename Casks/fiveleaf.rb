cask "fiveleaf" do
  arch arm: "arm64", intel: "amd64"

  version "0.1.3"
  sha256 arm:   "40c98925e4f95ec478660814a3590de31d3b4b94aa5762c454dd4e5345192144",
         intel: "b18cd3cd930527cc69d5313f5dc73ee492533f5198f1141899b1b79464e90df5"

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
