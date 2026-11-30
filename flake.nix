{
  # Not built yet: Nix was not on the machine that wrote this file. See
  # docs/DECISIONS.md, entry 7. The first build with Nix checks vendorHash
  # and writes flake.lock, which pins nixpkgs and so the Go toolchain.
  description = "bean-delivery-host: a relay and a blob store for bean's delivery, behind one secret path";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-25.11";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" "aarch64-darwin" "x86_64-darwin" ];
      each = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in
    {
      packages = each (pkgs: {
        default = pkgs.buildGoModule {
          pname = "bean-delivery-host";
          version = self.shortRev or "dirty";
          src = self;
          # The NAR hash of the folder that `go mod vendor` writes, with
          # Go 1.27.4. It was computed without Nix. A mismatch makes the
          # build stop and print the right hash.
          vendorHash = "sha256-qPWhXzlW8OHz0SK4XV/1ticVqF+65wL0MtKoJlcON9c=";
          env.CGO_ENABLED = "0";
          env.GOTOOLCHAIN = "local";
          ldflags = [ "-s" "-w" ];
          # The tests start servers on loopback, which a sandbox may refuse.
          # make check runs them.
          doCheck = false;
          meta.license = pkgs.lib.licenses.asl20;
          meta.mainProgram = "bean-delivery-host";
        };
      });
    };
}
