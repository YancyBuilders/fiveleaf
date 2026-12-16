cask "fiveleaf" do
  arch arm: "arm64", intel: "amd64"

  version "0.1.8"
  sha256 arm:   "5deb0286ba372a7d193de8f2e5eebf3c7c74645e169026e9429a68aef87aee2b",
         intel: "a139134c20502a61036cbf537643e8588aefbd322a6a072bafe8ff94e7cfffdb"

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
