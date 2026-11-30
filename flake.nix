{
  # flake.lock pins nixpkgs, and so the Go that builds the program. That Go
  # is the toolchain of go.mod, which the tests and CI use. See
  # docs/DECISIONS.md, entry 13.
  description = "bean-courier: a relay and a blob store for bean's delivery, behind one secret path";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" "aarch64-darwin" "x86_64-darwin" ];
      each = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in
    {
      packages = each (pkgs: {
        default = pkgs.buildGoModule {
          pname = "bean-courier";
          version = self.shortRev or "dirty";
          src = self;
          # The NAR hash of the folder that `go mod vendor` writes. A
          # change of a module makes the build stop and print the new one.
          vendorHash = "sha256-qPWhXzlW8OHz0SK4XV/1ticVqF+65wL0MtKoJlcON9c=";
          # The host only. cmd/bean-deliver is a module of its own, which
          # this module cannot build. See docs/DECISIONS.md, entry 16.
          subPackages = [ "." ];
          env.CGO_ENABLED = "0";
          env.GOTOOLCHAIN = "local";
          ldflags = [ "-s" "-w" ];
          # The tests start servers on loopback, which a sandbox may refuse.
          # make check runs them.
          doCheck = false;
          meta.license = pkgs.lib.licenses.asl20;
          meta.mainProgram = "bean-courier";
        };
      });
    };
}
