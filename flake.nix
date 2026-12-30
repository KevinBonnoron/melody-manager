{
  description = "MelodyManager development environment";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs = { self, nixpkgs }:
    let
      system = "x86_64-linux";
      pkgs = nixpkgs.legacyPackages.${system};
      # yt-dlp pins an exact EJS version in pyproject.toml. The wheel includes
      # the built scripts; the source distribution needs a separate pnpm build.
      yt-dlp-ejs = pkgs.python3Packages.buildPythonPackage rec {
        pname = "yt_dlp_ejs";
        version = "0.9.0";
        format = "wheel";
        src = pkgs.fetchPypi {
          inherit pname version format;
          dist = "py3";
          python = "py3";
          hash = "sha256-JmRePG74z5/h7Nmfu8VsTiVx7gDQ5AW/BCuM7u1VZZs=";
        };
        pythonImportsCheck = [ "yt_dlp_ejs" ];
      };
      yt-dlp-latest = (pkgs.yt-dlp.override {
        python3Packages = pkgs.python3Packages // { inherit yt-dlp-ejs; };
      }).overrideAttrs (_: rec {
        version = "2026.12.12";
        src = pkgs.fetchPypi {
          pname = "yt_dlp";
          inherit version;
          hash = "sha256-lyZnvnWL3OzFOkW9jK3Ra5DzasyNjjZ4vaPtu3/kSwo=";
        };
        # nixpkgs' postPatch rewrites version.py (UPDATE_HINT) which moved in
        # newer upstream; drop it for the bump.
        postPatch = "";
        doCheck = false;
        doInstallCheck = false;
      });
    in
    {
      devShells.${system}.default = pkgs.mkShell {
        packages = with pkgs; [
          bun
          go
          gopls
          go-task
          pocketbase
          mailpit
          ffmpeg
          yt-dlp-latest
          deno
          nodejs
          jdk21
          gradle
          lefthook
          # `task api` rebuilds and restarts the backend on Go changes; `task dev`
          # polls its health endpoint before starting the client.
          watchexec
          curl

          # Desktop client (Wails): it builds against the system webview rather
          # than shipping one, so the headers have to be here.
          pkg-config
          gtk4
          webkitgtk_6_0
        ];

        # Playwright downloads browsers that a Nix system cannot run: they are
        # dynamically linked against paths that do not exist here. The store has
        # patched ones, and the npm package must be pinned to the same version
        # as this driver or it refuses to use them.
        PLAYWRIGHT_BROWSERS_PATH = "${pkgs.playwright-driver.browsers}";
        PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD = "1";
        PLAYWRIGHT_SKIP_VALIDATE_HOST_REQUIREMENTS = "true";

        shellHook = ''
          if [ ! -d "$PWD/node_modules" ]; then
            echo "→ Dependencies missing. Run: bun install"
          fi
          lefthook install
        '';
      };
    };
}
