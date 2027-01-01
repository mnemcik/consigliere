# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/), and this project adheres to [Semantic Versioning](https://semver.org/).

## [2.17.0](https://github.com/mnemcik/consigliere/compare/v2.16.1...v2.17.0) (2027-01-01)


### Features

* update a workspace's framework content by itself at session start ([#606](https://github.com/mnemcik/consigliere/issues/606)) ([99498c6](https://github.com/mnemcik/consigliere/commit/99498c68b5c5e36f1c55be3eb573305b1eee4f3b))

## [2.16.1](https://github.com/mnemcik/consigliere/compare/v2.16.0...v2.16.1) (2026-12-29)


### Bug Fixes

* an older cg no longer rewrites a newer workspace ([#601](https://github.com/mnemcik/consigliere/issues/601)) ([8fc5aec](https://github.com/mnemcik/consigliere/commit/8fc5aec0d96fe84b1b0d6e7521f5ed0088a777a2))

## [2.16.0](https://github.com/mnemcik/consigliere/compare/v2.15.2...v2.16.0) (2026-12-29)


### Features

* cg hold marks an open session as waiting or set aside ([#595](https://github.com/mnemcik/consigliere/issues/595)) ([352f303](https://github.com/mnemcik/consigliere/commit/352f303d4b7816d93c96cdc0b6a9eb299a187f68))


### Bug Fixes

* the "cg updated" notice reaches Claude Code sessions ([#596](https://github.com/mnemcik/consigliere/issues/596)) ([7859ad4](https://github.com/mnemcik/consigliere/commit/7859ad4f5b9e24ac80bef39b231de123b14e27bc))

## [2.15.2](https://github.com/mnemcik/consigliere/compare/v2.15.1...v2.15.2) (2026-12-29)


### Bug Fixes

* a workspace with a marker that cg doesn't follow keeps its own push rules ([#594](https://github.com/mnemcik/consigliere/issues/594)) ([7936a79](https://github.com/mnemcik/consigliere/commit/7936a79bafa24f9663f90c6fc93a2661737055b8))
* an entry of a known workspace says what kind of folder it holds ([#590](https://github.com/mnemcik/consigliere/issues/590)) ([dd23f2e](https://github.com/mnemcik/consigliere/commit/dd23f2e3d588c3c0e1fe00370ae8d2f0dfa2927e))
* cg looks at where a link leads before it follows it ([#592](https://github.com/mnemcik/consigliere/issues/592)) ([71a2bef](https://github.com/mnemcik/consigliere/commit/71a2bef73651ab0d716bc058bbbe5d67df3704ad))
* session commands follow the agent only into a workspace a session was started in ([#585](https://github.com/mnemcik/consigliere/issues/585)) ([014d2e3](https://github.com/mnemcik/consigliere/commit/014d2e3fb3f1e3ebbaaa1eee730b264a44b2eadd))

## [2.15.1](https://github.com/mnemcik/consigliere/compare/v2.15.0...v2.15.1) (2026-12-28)


### Bug Fixes

* a mistake in .cg.json no longer turns off the push check ([#575](https://github.com/mnemcik/consigliere/issues/575)) ([eab88c3](https://github.com/mnemcik/consigliere/commit/eab88c3d88300455163a2ff8286cb5fc5e4d0c23))
* the push check doesn't repeat its work for a command in many folders ([#583](https://github.com/mnemcik/consigliere/issues/583)) ([e7bd323](https://github.com/mnemcik/consigliere/commit/e7bd323aeb17a4bb6b66807deb86c9ac602db168))

## [2.15.0](https://github.com/mnemcik/consigliere/compare/v2.14.0...v2.15.0) (2026-12-28)


### Features

* a push gets an allow only from a table row that names its repository ([#571](https://github.com/mnemcik/consigliere/issues/571)) ([55999dd](https://github.com/mnemcik/consigliere/commit/55999ddc81c54c6cad16b79e0890673813d7ade0))

## [2.14.0](https://github.com/mnemcik/consigliere/compare/v2.13.0...v2.14.0) (2026-12-28)


### Features

* the push check reads git options before push ([#565](https://github.com/mnemcik/consigliere/issues/565)) ([5fcb7e2](https://github.com/mnemcik/consigliere/commit/5fcb7e25ce1639b452a0284a388528699c3e751e))

## [2.13.0](https://github.com/mnemcik/consigliere/compare/v2.12.4...v2.13.0) (2026-12-27)


### Features

* the session-start gate gets short once the area and project are recorded ([#562](https://github.com/mnemcik/consigliere/issues/562)) ([09f79fb](https://github.com/mnemcik/consigliere/commit/09f79fb5bedb3a45ad19985b1c733322015af26f))


### Bug Fixes

* update go to v1.27.5 ([#537](https://github.com/mnemcik/consigliere/issues/537)) ([cdcb76a](https://github.com/mnemcik/consigliere/commit/cdcb76ac97b687253cac20fcb88e91127430ea1e))

## [2.12.4](https://github.com/mnemcik/consigliere/compare/v2.12.3...v2.12.4) (2026-12-26)


### Bug Fixes

* find or report every pause in another worktree ([#551](https://github.com/mnemcik/consigliere/issues/551)) ([15ad9d3](https://github.com/mnemcik/consigliere/commit/15ad9d3b6837238e58d65ba43ea775b9339ee6af))
* JSON errors can't print a line from the file that was read ([#555](https://github.com/mnemcik/consigliere/issues/555)) ([b65da59](https://github.com/mnemcik/consigliere/commit/b65da59e3f880ebcbf0f43c9ed6f67ae866af914))
* keep the installed cg when a new version doesn't start ([#547](https://github.com/mnemcik/consigliere/issues/547)) ([b33c281](https://github.com/mnemcik/consigliere/commit/b33c281b5707629de84ba1c156cdf5bf94cd0b4f))

## [2.12.3](https://github.com/mnemcik/consigliere/compare/v2.12.2...v2.12.3) (2026-12-26)


### Bug Fixes

* a landing takes turns with the commands that change the workspace ([#538](https://github.com/mnemcik/consigliere/issues/538)) ([6b9c711](https://github.com/mnemcik/consigliere/commit/6b9c71105f28dca905debe9b9104ac8776d8a59e))
* allow a git push only when the whole command can be read ([#534](https://github.com/mnemcik/consigliere/issues/534)) ([d0e93aa](https://github.com/mnemcik/consigliere/commit/d0e93aacfa197213b745bcef499fdd2534bbed05))
* keep running a user's git hook that is a link to another hook ([#533](https://github.com/mnemcik/consigliere/issues/533)) ([87ede35](https://github.com/mnemcik/consigliere/commit/87ede353bdc82b6f69e77f7da48c2f0cba928f15))
* treat names like ß and ss as one file, and keep another program's edit when a rename stops ([#546](https://github.com/mnemcik/consigliere/issues/546)) ([79b8bd9](https://github.com/mnemcik/consigliere/commit/79b8bd9669aacd9867264a7b5ee11e0e47bbebb5))
* update the main checkout when the landing branch is an alias ([#542](https://github.com/mnemcik/consigliere/issues/542)) ([a038f46](https://github.com/mnemcik/consigliere/commit/a038f46805a0c9e789ce7a40dc362dc0d4fcb813))

## [2.12.2](https://github.com/mnemcik/consigliere/compare/v2.12.1...v2.12.2) (2026-12-25)


### Bug Fixes

* build and test with Go 1.26.12 ([#530](https://github.com/mnemcik/consigliere/issues/530)) ([ad2477a](https://github.com/mnemcik/consigliere/commit/ad2477a062b825af21c5da0c8d21790b569fa10c))
* name the landing branch by its full ref name ([#523](https://github.com/mnemcik/consigliere/issues/523)) ([125f3ec](https://github.com/mnemcik/consigliere/commit/125f3ecbf250ad838ed3d66949e454f3aa59e0a9))
* run git hook scripts without a temporary file ([#525](https://github.com/mnemcik/consigliere/issues/525)) ([16251aa](https://github.com/mnemcik/consigliere/commit/16251aa9428b73abe93a440b7b71ffbc308f4ca7))
* treat linked files as separate entries when extensions are updated ([#531](https://github.com/mnemcik/consigliere/issues/531)) ([31266cc](https://github.com/mnemcik/consigliere/commit/31266cc2c6cfa492d835cece6a97d214d79fcdf8))

## [2.12.1](https://github.com/mnemcik/consigliere/compare/v2.12.0...v2.12.1) (2026-12-25)


### Bug Fixes

* let one cg run at a time install or remove git hooks ([#510](https://github.com/mnemcik/consigliere/issues/510)) ([d6fde06](https://github.com/mnemcik/consigliere/commit/d6fde06cf6e83c3b9d4b07a80dd2a05e1b15f439))
* name a linked skill file an update leaves, and rename a shared deleted note in either order ([#505](https://github.com/mnemcik/consigliere/issues/505)) ([8fb4613](https://github.com/mnemcik/consigliere/commit/8fb46137efe8af7c8ae5760c86d05a9abbf728f4))
* say when paused projects couldn't be looked up ([#507](https://github.com/mnemcik/consigliere/issues/507)) ([570ffa0](https://github.com/mnemcik/consigliere/commit/570ffa02990aa9d07799aed74ecb82180fdfc675))

## [2.12.0](https://github.com/mnemcik/consigliere/compare/v2.11.0...v2.12.0) (2026-12-25)


### Features

* rename cg's own extensions in place, and undo a failed update completely ([#495](https://github.com/mnemcik/consigliere/issues/495)) ([2c2dd69](https://github.com/mnemcik/consigliere/commit/2c2dd69a3d8a93bafe16b75ca716aa15f39f0511))
* rename old project and area names at session start ([#491](https://github.com/mnemcik/consigliere/issues/491)) ([a0edb8d](https://github.com/mnemcik/consigliere/commit/a0edb8dd26a2eb5c297e661b0357d1f375686380))
* reserve cg- names for cg's own extensions, and one source for each name ([#490](https://github.com/mnemcik/consigliere/issues/490)) ([cdf9279](https://github.com/mnemcik/consigliere/commit/cdf927969516329472c7333e3f416daf098b22f4))


### Bug Fixes

* a rename goes by the landing settings as they are after its wait ([#514](https://github.com/mnemcik/consigliere/issues/514)) ([527cffb](https://github.com/mnemcik/consigliere/commit/527cffb14232389604930b6760a3618f3175ec3c))
* check which repository an extension store entry belongs to ([#496](https://github.com/mnemcik/consigliere/issues/496)) ([c55ad9b](https://github.com/mnemcik/consigliere/commit/c55ad9b22b248fbf60185d8fc074a8841ca670a8))
* make extension commands and the automatic rename take turns ([#503](https://github.com/mnemcik/consigliere/issues/503)) ([40bb2ec](https://github.com/mnemcik/consigliere/commit/40bb2ec2f8718de6f8102be08d2ac655a83f83db))

## [2.11.0](https://github.com/mnemcik/consigliere/compare/v2.10.0...v2.11.0) (2026-12-24)


### Features

* find a paused project under its old and its new name ([#484](https://github.com/mnemcik/consigliere/issues/484)) ([f20f735](https://github.com/mnemcik/consigliere/commit/f20f735c5bdf731d14d47a0afa4d39c8e90b5921))
* refuse unsafe file names in extensions ([#487](https://github.com/mnemcik/consigliere/issues/487)) ([cb96335](https://github.com/mnemcik/consigliere/commit/cb96335d3a6f0a973c853a7def4be34dac308f18))


### Bug Fixes

* keep a worktree with edits that git was told not to report ([#482](https://github.com/mnemcik/consigliere/issues/482)) ([0ebdbca](https://github.com/mnemcik/consigliere/commit/0ebdbca447d02bf561d6ba7896e406c528c78219))
* read extension ledgers and earlier sources with the usual checks ([#478](https://github.com/mnemcik/consigliere/issues/478)) ([0530a1d](https://github.com/mnemcik/consigliere/commit/0530a1d2d4a445054caa82bd2226b62ec69909b7))

## [2.10.0](https://github.com/mnemcik/consigliere/compare/v2.9.0...v2.10.0) (2026-12-24)


### Features

* land branches made before a project or area was renamed ([#470](https://github.com/mnemcik/consigliere/issues/470)) ([abbe365](https://github.com/mnemcik/consigliere/commit/abbe36582ec9d23ce8d415d7af27ae26a1875dba))


### Bug Fixes

* ask gh only about hosts it is known to be used for ([#480](https://github.com/mnemcik/consigliere/issues/480)) ([493b5aa](https://github.com/mnemcik/consigliere/commit/493b5aa5adbba26d66ebc75afc168fc563bb3dc5))
* compare every extension file the same way, and keep one renamed by case ([#471](https://github.com/mnemcik/consigliere/issues/471)) ([a25548e](https://github.com/mnemcik/consigliere/commit/a25548e7d13f0455e446a435276ac4269dde122d))
* delete a pause's backup branch once its work has landed ([#469](https://github.com/mnemcik/consigliere/issues/469)) ([440d4c2](https://github.com/mnemcik/consigliere/commit/440d4c2415feba747201fe69434b7584c629cba1))

## [2.9.0](https://github.com/mnemcik/consigliere/compare/v2.8.0...v2.9.0) (2026-12-23)


### Features

* rename old project and area names with cg migrate names --apply ([#462](https://github.com/mnemcik/consigliere/issues/462)) ([1d954cc](https://github.com/mnemcik/consigliere/commit/1d954cce271c3629bac45d230a17aad989f0043d))
* the wrap cleans up what is safe and asks once about the rest ([#465](https://github.com/mnemcik/consigliere/issues/465)) ([945da51](https://github.com/mnemcik/consigliere/commit/945da51d28a776b00c767cfa281ac8c8235bb27b))

## [2.8.0](https://github.com/mnemcik/consigliere/compare/v2.7.0...v2.8.0) (2026-12-23)


### Features

* list a worktree's ignored files and refuse to delete unclear ones ([#460](https://github.com/mnemcik/consigliere/issues/460)) ([f1964c4](https://github.com/mnemcik/consigliere/commit/f1964c4c13251f538c4849b3008fdf344aa3ad4d))


### Bug Fixes

* refuse extension hook files in .git/ ([#458](https://github.com/mnemcik/consigliere/issues/458)) ([fbbdf43](https://github.com/mnemcik/consigliere/commit/fbbdf43ed0e7b2986628ae516d0a9b2299e27dd0))

## [2.7.0](https://github.com/mnemcik/consigliere/compare/v2.6.2...v2.7.0) (2026-12-23)


### Features

* cg worktree remove recognises squash-merged branches ([#448](https://github.com/mnemcik/consigliere/issues/448)) ([555811c](https://github.com/mnemcik/consigliere/commit/555811c31ccd7a10ec7332ebf92d5beebb9c0d2f))
* list project and area names that break the name rule, and warn when one is claimed ([#436](https://github.com/mnemcik/consigliere/issues/436)) ([f8ff9b1](https://github.com/mnemcik/consigliere/commit/f8ff9b1698e125ab9bc2c780f6c0bf7e55dfb1da))


### Bug Fixes

* check install destinations before applying an extension ([#451](https://github.com/mnemcik/consigliere/issues/451)) ([967ac7d](https://github.com/mnemcik/consigliere/commit/967ac7d000aa368966613b5c9af82d43360c7c05))
* pass /match-project prompts that start with - to cg match as text ([#453](https://github.com/mnemcik/consigliere/issues/453)) ([381fd3f](https://github.com/mnemcik/consigliere/commit/381fd3f4edf7296477862d117061b69020afb5c8))
* refuse a hook install path another extension has ([#444](https://github.com/mnemcik/consigliere/issues/444)) ([5537866](https://github.com/mnemcik/consigliere/commit/5537866a5f929d6850ece588a34e01c62b0aa33d))

## [2.6.2](https://github.com/mnemcik/consigliere/compare/v2.6.1...v2.6.2) (2026-12-22)


### Bug Fixes

* limit git clones and fetches to https, ssh, git and file ([#435](https://github.com/mnemcik/consigliere/issues/435)) ([b0387b5](https://github.com/mnemcik/consigliere/commit/b0387b55aef51f849321e6acff48e2ef45b4753c))

## [2.6.1](https://github.com/mnemcik/consigliere/compare/v2.6.0...v2.6.1) (2026-12-18)


### Bug Fixes

* hide userinfo credentials in printed repo and registry URLs ([#430](https://github.com/mnemcik/consigliere/issues/430)) ([d92a93c](https://github.com/mnemcik/consigliere/commit/d92a93c29e6fd38fdf0cef9102aba86aeb11b3ee))

## [2.6.0](https://github.com/mnemcik/consigliere/compare/v2.5.14...v2.6.0) (2026-12-18)


### Features

* keep the ignored files of an external worktree /wrap removes without asking ([#429](https://github.com/mnemcik/consigliere/issues/429)) ([4870106](https://github.com/mnemcik/consigliere/commit/4870106c55663e41e0e5bcd9cccd289c23472229))

## [2.5.14](https://github.com/mnemcik/consigliere/compare/v2.5.13...v2.5.14) (2026-12-18)


### Bug Fixes

* /cg-init runs only cg init or cg init --force, never the typed text ([#424](https://github.com/mnemcik/consigliere/issues/424)) ([a60ae9e](https://github.com/mnemcik/consigliere/commit/a60ae9ed35ffea559cdc05e430b4141146fc2a2f))
* **share:** one URL rule for the repo check and the credential redaction ([#426](https://github.com/mnemcik/consigliere/issues/426)) ([ca8057c](https://github.com/mnemcik/consigliere/commit/ca8057c94596b3b1d5e83db8205134cacb43813c))

## [2.5.13](https://github.com/mnemcik/consigliere/compare/v2.5.12...v2.5.13) (2026-12-14)


### Bug Fixes

* validate extension entries, ledgers and share repo URLs when cg loads them ([#413](https://github.com/mnemcik/consigliere/issues/413)) ([162dcdf](https://github.com/mnemcik/consigliere/commit/162dcdfc8910edbb2d32300a7df0403b6b7df5ed))

## [2.5.12](https://github.com/mnemcik/consigliere/compare/v2.5.11...v2.5.12) (2026-12-13)


### Bug Fixes

* pass the /match-project prompt to cg match as one single-quoted argument ([#409](https://github.com/mnemcik/consigliere/issues/409)) ([4759bf8](https://github.com/mnemcik/consigliere/commit/4759bf82ce94a23ece119d37654a6d9835b52ce5))

## [2.5.11](https://github.com/mnemcik/consigliere/compare/v2.5.10...v2.5.11) (2026-12-13)


### Bug Fixes

* neutralise untrusted values in everything cg prints ([#405](https://github.com/mnemcik/consigliere/issues/405)) ([1ffc104](https://github.com/mnemcik/consigliere/commit/1ffc104a6d7bb04814ba979822d87967bf2807aa))

## [2.5.10](https://github.com/mnemcik/consigliere/compare/v2.5.9...v2.5.10) (2026-12-13)


### Bug Fixes

* drop the workspace-local cg fallback from shipped commands ([#402](https://github.com/mnemcik/consigliere/issues/402)) ([a4b5a59](https://github.com/mnemcik/consigliere/commit/a4b5a59dfd76abcea3450fad4c3504e0dca59f7e))

## [2.5.9](https://github.com/mnemcik/consigliere/compare/v2.5.8...v2.5.9) (2026-12-11)


### Bug Fixes

* read push-policy area files without following links ([#400](https://github.com/mnemcik/consigliere/issues/400)) ([5bb97d2](https://github.com/mnemcik/consigliere/commit/5bb97d28aa9b15bb19cb246d7925a0c45d0524b6))

## [2.5.8](https://github.com/mnemcik/consigliere/compare/v2.5.7...v2.5.8) (2026-12-11)


### Bug Fixes

* read the project index, READMEs and area files without following links ([#398](https://github.com/mnemcik/consigliere/issues/398)) ([2631e12](https://github.com/mnemcik/consigliere/commit/2631e1281bad74b52893a788d1482e848b8bebd4))

## [2.5.7](https://github.com/mnemcik/consigliere/compare/v2.5.6...v2.5.7) (2026-12-11)


### Bug Fixes

* keep the verb from the loop in externalDispatch (G602) ([#389](https://github.com/mnemcik/consigliere/issues/389)) ([270dd1f](https://github.com/mnemcik/consigliere/commit/270dd1f06c0abd6ad85057e36dc5e9f82bf46013))
* mark the workspace text match-project reads as data ([#394](https://github.com/mnemcik/consigliere/issues/394)) ([d88223b](https://github.com/mnemcik/consigliere/commit/d88223b00553df12591a7b5955c9e218e11ca010))
* neutralise the badge file, worktree and repository paths in session messages ([#392](https://github.com/mnemcik/consigliere/issues/392)) ([c8ecf6b](https://github.com/mnemcik/consigliere/commit/c8ecf6be40d3592745d4a4bb31d7550dc36fe012))
* neutralise the repository path in the gate and worktree messages ([#391](https://github.com/mnemcik/consigliere/issues/391)) ([6f6603d](https://github.com/mnemcik/consigliere/commit/6f6603daedae56147f9fa8b2f05be94afcef5f48))

## [2.5.6](https://github.com/mnemcik/consigliere/compare/v2.5.5...v2.5.6) (2026-12-09)


### Bug Fixes

* print the resume notice's re-enter command only for a valid session slug ([#384](https://github.com/mnemcik/consigliere/issues/384)) ([d978f4d](https://github.com/mnemcik/consigliere/commit/d978f4de89581b59e3e5c0b7b68f974292ffa0ef))

## [2.5.5](https://github.com/mnemcik/consigliere/compare/v2.5.4...v2.5.5) (2026-12-09)


### Bug Fixes

* use a project index Folder cell only when it is a single path segment ([#379](https://github.com/mnemcik/consigliere/issues/379)) ([b3ab977](https://github.com/mnemcik/consigliere/commit/b3ab977b57a5dcd9944090ad4a226f9e8893c854))

## [2.5.4](https://github.com/mnemcik/consigliere/compare/v2.5.3...v2.5.4) (2026-12-09)


### Bug Fixes

* read hook settings only from the session's workspace and accept only a plain landing branch ([#376](https://github.com/mnemcik/consigliere/issues/376)) ([a1f8053](https://github.com/mnemcik/consigliere/commit/a1f80531370c03c6eb780c9c276eb01beb5a28c4))

## [2.5.3](https://github.com/mnemcik/consigliere/compare/v2.5.2...v2.5.3) (2026-12-09)


### Bug Fixes

* use session-context lock and state files and their folder only when they are what cg created ([#374](https://github.com/mnemcik/consigliere/issues/374)) ([e265cc8](https://github.com/mnemcik/consigliere/commit/e265cc822ce99852e405a331a511015ea09eeb98))

## [2.5.2](https://github.com/mnemcik/consigliere/compare/v2.5.1...v2.5.2) (2026-12-07)


### Bug Fixes

* read session badges once, as regular files only ([#369](https://github.com/mnemcik/consigliere/issues/369)) ([533258e](https://github.com/mnemcik/consigliere/commit/533258ef4fc19465df16843b2174f721ee2b55e8))

## [2.5.1](https://github.com/mnemcik/consigliere/compare/v2.5.0...v2.5.1) (2026-12-06)


### Bug Fixes

* neutralise badge values on output and build paths only from path-safe ones ([#363](https://github.com/mnemcik/consigliere/issues/363)) ([8ad90b1](https://github.com/mnemcik/consigliere/commit/8ad90b18cabbb6f64e457ec84803869498807a3c))

## [2.5.0](https://github.com/mnemcik/consigliere/compare/v2.4.0...v2.5.0) (2026-12-06)


### Features

* record, list and clean up session worktrees of external repositories ([#359](https://github.com/mnemcik/consigliere/issues/359)) ([77090ab](https://github.com/mnemcik/consigliere/commit/77090ab92a875b9d44c29fbbe5424c8873a9ef62))

## [2.4.0](https://github.com/mnemcik/consigliere/compare/v2.3.0...v2.4.0) (2026-12-04)


### Features

* cg init creates the indexes without the # column ([#357](https://github.com/mnemcik/consigliere/issues/357)) ([3977217](https://github.com/mnemcik/consigliere/commit/39772177277f1da296642d696469fe8a1ccdac63))
* session worktrees and a write-time prompt for repositories outside the workspace ([#353](https://github.com/mnemcik/consigliere/issues/353)) ([5f9118a](https://github.com/mnemcik/consigliere/commit/5f9118a4a173afecebdca1c2dca3cc633ddd63ac))

## [2.3.0](https://github.com/mnemcik/consigliere/compare/v2.2.0...v2.3.0) (2026-12-03)


### Features

* read the project index by column name; index rows are identified by slug ([#345](https://github.com/mnemcik/consigliere/issues/345)) ([8074a08](https://github.com/mnemcik/consigliere/commit/8074a082dd0268dfc70d2a2da5a194607c766ab7))

## [2.2.0](https://github.com/mnemcik/consigliere/compare/v2.1.0...v2.2.0) (2026-12-03)


### Features

* **active:** --all lists every badge with a stale state, an RFC 3339 time and the worktree ([#341](https://github.com/mnemcik/consigliere/issues/341)) ([f180807](https://github.com/mnemcik/consigliere/commit/f1808071400fe78979c590050b0c00587c71f659))

## [2.1.0](https://github.com/mnemcik/consigliere/compare/v2.0.0...v2.1.0) (2026-12-03)


### Features

* **start:** choose the Claude config folder from an uncommitted .cg.local.json ([#336](https://github.com/mnemcik/consigliere/issues/336)) ([3fed44b](https://github.com/mnemcik/consigliere/commit/3fed44bd06c72e42063c9d419212f1737852399b))

## [2.0.0](https://github.com/mnemcik/consigliere/compare/v1.32.1...v2.0.0) (2026-11-27)


### ⚠ BREAKING CHANGES

* extensions contribute skills that cg manages ([#318](https://github.com/mnemcik/consigliere/issues/318))
* extension manifests declare commands as `contributes.commands` (manifest v2); the `subcommands` form is no longer read. Update cg on every machine that shares the workspace first (cg 1.x can't restore manifest v2 versions), then run `cg extension update` once the extensions' v2 versions are published (one run updates every installed extension, including `tmux` for the workspace variable in tmux sessions). An update run before that fetches the old manifests, which then contribute no commands. Extension authors move `subcommands` to `commands` and set `"manifest": 2`.

### Features

* extension commands declared in manifests; sessions carry their workspace ([#303](https://github.com/mnemcik/consigliere/issues/303)) ([10d241c](https://github.com/mnemcik/consigliere/commit/10d241c622219ab653074bf63a297c997bba5e36))
* extensions contribute skills that cg manages ([#318](https://github.com/mnemcik/consigliere/issues/318)) ([6780c88](https://github.com/mnemcik/consigliere/commit/6780c8883f12c111f0b4656bf3fe206ef709cc57))
* extensions state the cg version they need (requires.cg) ([#324](https://github.com/mnemcik/consigliere/issues/324)) ([fff9f43](https://github.com/mnemcik/consigliere/commit/fff9f437a74d1a3d21f8bc860abca683e937f9c3))
* matcher and if filters on extension hooks (manifest v2) ([#323](https://github.com/mnemcik/consigliere/issues/323)) ([5c4aa50](https://github.com/mnemcik/consigliere/commit/5c4aa504c01398df6de0ff2217b221d39a4cb6d4))

## [1.32.1](https://github.com/mnemcik/consigliere/compare/v1.32.0...v1.32.1) (2026-11-16)


### Bug Fixes

* **session:** add the set-context instruction to every session gate ([#202](https://github.com/mnemcik/consigliere/issues/202)) ([77bef82](https://github.com/mnemcik/consigliere/commit/77bef824d92a2b0ba36f0e5b0b7038238b707778))

## [1.32.0](https://github.com/mnemcik/consigliere/compare/v1.31.0...v1.32.0) (2026-11-16)


### Features

* cg start and bare cg start the workspace's AI session ([#235](https://github.com/mnemcik/consigliere/issues/235)) ([7349761](https://github.com/mnemcik/consigliere/commit/73497615a13bc96b98d9d9f3e57992592bdedad9))
* **extension:** launcher contribution wraps the agent cg start runs ([#237](https://github.com/mnemcik/consigliere/issues/237)) ([12b199f](https://github.com/mnemcik/consigliere/commit/12b199f22fdc5568e16f858d130d9abf13eaa2b5))

## [1.31.0](https://github.com/mnemcik/consigliere/compare/v1.30.2...v1.31.0) (2026-11-16)


### Features

* **wrap:** capture improvement findings across everything a session touched ([#233](https://github.com/mnemcik/consigliere/issues/233)) ([772f199](https://github.com/mnemcik/consigliere/commit/772f199c2ff0d7c6e5fbefd95978bda1708931f0))

## [1.30.2](https://github.com/mnemcik/consigliere/compare/v1.30.1...v1.30.2) (2026-11-13)


### Bug Fixes

* **extension:** resolve a co-located extension's subcommand under its subdir ([#210](https://github.com/mnemcik/consigliere/issues/210)) ([aefadc5](https://github.com/mnemcik/consigliere/commit/aefadc529e11c37a7d0654a202515a76efd2e5ce))

## [1.30.1](https://github.com/mnemcik/consigliere/compare/v1.30.0...v1.30.1) (2026-11-13)


### Bug Fixes

* **session:** find a paused project's resume.md from any worktree ([#208](https://github.com/mnemcik/consigliere/issues/208)) ([28d6bf7](https://github.com/mnemcik/consigliere/commit/28d6bf7a8e456065606f021ed7adb31dfaf61633))

## [1.30.0](https://github.com/mnemcik/consigliere/compare/v1.29.0...v1.30.0) (2026-10-16)


### Features

* **gitx:** classify remote auth and unreachable failures ([#183](https://github.com/mnemcik/consigliere/issues/183)) ([8bdb9ec](https://github.com/mnemcik/consigliere/commit/8bdb9eca2dd2c5b02fa6b80a4069e4608a78956b))
* standing projects with no finish line ([#181](https://github.com/mnemcik/consigliere/issues/181)) ([4e033c8](https://github.com/mnemcik/consigliere/commit/4e033c80f19db3aed586edfc0a0fafb07d6b7c0a))


### Bug Fixes

* **init:** keep configured .cg.json settings on --force ([#179](https://github.com/mnemcik/consigliere/issues/179)) ([c8f9cdd](https://github.com/mnemcik/consigliere/commit/c8f9cdda74007d30232e15926d19d6e2d684cdce))
* **share:** handle a case-only rename when staging ([#180](https://github.com/mnemcik/consigliere/issues/180)) ([2162c2b](https://github.com/mnemcik/consigliere/commit/2162c2b51e2008b3e18635c6cca2e6d3d49586ac))
* **wrap:** close every copy of a finished todo item ([#190](https://github.com/mnemcik/consigliere/issues/190)) ([2a235fb](https://github.com/mnemcik/consigliere/commit/2a235fb71756c66e13d8436a27bea33866347a77))

## [1.29.0](https://github.com/mnemcik/consigliere/compare/v1.28.1...v1.29.0) (2026-10-14)


### Features

* **extension:** list extension notes in the notes index ([#175](https://github.com/mnemcik/consigliere/issues/175)) ([99714a7](https://github.com/mnemcik/consigliere/commit/99714a7c741239eb85bb8997898e26c038f990fd))

## [1.28.1](https://github.com/mnemcik/consigliere/compare/v1.28.0...v1.28.1) (2026-10-13)


### Bug Fixes

* **windows:** find Git Bash for hooks and the status line, and warn without it ([#173](https://github.com/mnemcik/consigliere/issues/173)) ([e2ea90f](https://github.com/mnemcik/consigliere/commit/e2ea90f45de1810bce1c41283b6995574c7d5120))

## [1.28.0](https://github.com/mnemcik/consigliere/compare/v1.27.0...v1.28.0) (2026-10-13)


### Features

* **extension:** keep files the user changed; raise conflicts at session start ([#166](https://github.com/mnemcik/consigliere/issues/166)) ([c4f24cc](https://github.com/mnemcik/consigliere/commit/c4f24cc89f035c4698e4fbe8ec68c008b39df609))


### Bug Fixes

* make cg and its tests work on Windows, and test it there in CI ([#167](https://github.com/mnemcik/consigliere/issues/167)) ([005689a](https://github.com/mnemcik/consigliere/commit/005689add57caae7288322485d1e50a5f8f6c284))
* make cg line-ending agnostic in workspaces, and check scripts out with LF ([#172](https://github.com/mnemcik/consigliere/issues/172)) ([dd71655](https://github.com/mnemcik/consigliere/commit/dd716552a09fe141a85d01129b89573951867149))

## [1.27.0](https://github.com/mnemcik/consigliere/compare/v1.26.0...v1.27.0) (2026-10-12)


### Features

* **extension:** per-commit extension store ([#165](https://github.com/mnemcik/consigliere/issues/165)) ([9a3e1e6](https://github.com/mnemcik/consigliere/commit/9a3e1e646589c45c0dbdcabb39a181e68c6cf470))


### Bug Fixes

* **extension:** write workspace files atomically ([#163](https://github.com/mnemcik/consigliere/issues/163)) ([755abba](https://github.com/mnemcik/consigliere/commit/755abba0e6fa57874c026ae89c9fbdfeeb828aea))

## [1.26.0](https://github.com/mnemcik/consigliere/compare/v1.25.0...v1.26.0) (2026-10-12)


### Features

* **extension:** gitignore contribution point ([#160](https://github.com/mnemcik/consigliere/issues/160)) ([2e905d1](https://github.com/mnemcik/consigliere/commit/2e905d15f57ce985e92e90469e142f090d5fc06a))


### Bug Fixes

* follow-ups from the remote-free and git-hooks reviews ([#157](https://github.com/mnemcik/consigliere/issues/157)) ([cbc5d43](https://github.com/mnemcik/consigliere/commit/cbc5d435cc3f7d5c2e025193411cdfa0aa357e1c))

## [1.25.0](https://github.com/mnemcik/consigliere/compare/v1.24.1...v1.25.0) (2026-10-06)


### Features

* **extension:** git-hooks contribution point ([#154](https://github.com/mnemcik/consigliere/issues/154)) ([17dbc4a](https://github.com/mnemcik/consigliere/commit/17dbc4aa0563e5b2671162f98ca30f86fd95ddc2))
* **worktree:** local landing strategy for remote-free workspaces ([#152](https://github.com/mnemcik/consigliere/issues/152)) ([c6ec0dc](https://github.com/mnemcik/consigliere/commit/c6ec0dcba04edb73e0f91aebf493b94cf4dffa41))

## [1.24.1](https://github.com/mnemcik/consigliere/compare/v1.24.0...v1.24.1) (2026-10-05)


### Bug Fixes

* commands act on the worktree they run in, not the main checkout ([#148](https://github.com/mnemcik/consigliere/issues/148)) ([d296afe](https://github.com/mnemcik/consigliere/commit/d296afe1636bbe3e945683f7d8f4637d96062e99))
* **sync:** cg sync --apply records the framework version in .cg.json too ([#149](https://github.com/mnemcik/consigliere/issues/149)) ([4ec7590](https://github.com/mnemcik/consigliere/commit/4ec75900871c88671c7cab88b3c79da5d8716ed5))
* **worktree:** land fast-forwards the checkout that holds the landing branch ([#150](https://github.com/mnemcik/consigliere/issues/150)) ([d533236](https://github.com/mnemcik/consigliere/commit/d533236ede75dcad100a46b0dde62de5fbabaef6))

## [1.24.0](https://github.com/mnemcik/consigliere/compare/v1.23.0...v1.24.0) (2026-10-04)


### Features

* **migrate:** cg migrate converts items from ## Meta to frontmatter ([#145](https://github.com/mnemcik/consigliere/issues/145)) ([823fe8b](https://github.com/mnemcik/consigliere/commit/823fe8bb700ad4656806e526678119c3cb2fcf29))

## [1.23.0](https://github.com/mnemcik/consigliere/compare/v1.22.0...v1.23.0) (2026-10-04)


### Features

* **templates:** new items carry YAML frontmatter instead of ## Meta ([#143](https://github.com/mnemcik/consigliere/issues/143)) ([a433cd0](https://github.com/mnemcik/consigliere/commit/a433cd04738717118e8177ebc7072404dd4b4e96))

## [1.22.0](https://github.com/mnemcik/consigliere/compare/v1.21.0...v1.22.0) (2026-10-04)


### Features

* **share:** read shareable README fields from frontmatter ([#141](https://github.com/mnemcik/consigliere/issues/141)) ([4010d2c](https://github.com/mnemcik/consigliere/commit/4010d2c933dc22e7f3821f427092b522c09ee3bb))

## [1.21.0](https://github.com/mnemcik/consigliere/compare/v1.20.1...v1.21.0) (2026-10-02)


### Features

* **sync:** reconcile framework .claude/ files (skills, commands, hooks) ([#132](https://github.com/mnemcik/consigliere/issues/132)) ([83a5bac](https://github.com/mnemcik/consigliere/commit/83a5bac56c128233acf7b3447ef611310759748e))

## [1.20.1](https://github.com/mnemcik/consigliere/compare/v1.20.0...v1.20.1) (2026-09-30)


### Bug Fixes

* **wrap:** point Phase 4 at insights/DRAFTS.md, the index cg init creates ([#128](https://github.com/mnemcik/consigliere/issues/128)) ([953b29f](https://github.com/mnemcik/consigliere/commit/953b29f9ffbe8f5d1d6a488cfad9c15ad3a166f1))
* **wrap:** release the session claim before the summary and give Phase 6 a summary line ([#126](https://github.com/mnemcik/consigliere/issues/126)) ([1b9dc0c](https://github.com/mnemcik/consigliere/commit/1b9dc0ce976f07339821932662cb9f2ddea30bf9))

## [1.20.0](https://github.com/mnemcik/consigliere/compare/v1.19.0...v1.20.0) (2026-09-30)


### Features

* **session:** release clean claims on Claude Code SessionEnd ([d2c36f7](https://github.com/mnemcik/consigliere/commit/d2c36f77c1205bd8fb07d8ed8fa3a0f30f56aa71)), closes [#112](https://github.com/mnemcik/consigliere/issues/112)


### Bug Fixes

* **session:** add `cg session set-context` to create the badge file ([f3faf1f](https://github.com/mnemcik/consigliere/commit/f3faf1fd6f3de23b17e477a6e92933dc5daf5911)), closes [#89](https://github.com/mnemcik/consigliere/issues/89)
* **session:** address review on set-context ([cc8b04b](https://github.com/mnemcik/consigliere/commit/cc8b04b59db8c35be0d1e34f64a61c47e3bdbee2))
* **session:** delete a lock file only while holding its lock ([1f9a1cb](https://github.com/mnemcik/consigliere/commit/1f9a1cb16680be58ccb380f1811f60f0ea5b39c0))
* **session:** identify the pausing session by an explicit pause marker ([#119](https://github.com/mnemcik/consigliere/issues/119)) ([b06c08e](https://github.com/mnemcik/consigliere/commit/b06c08e2ec5a76d3f02f6a4b4f1f18dca53dbd0d))
* **session:** keep a resuming session live until resume.md is deleted ([3d92ac3](https://github.com/mnemcik/consigliere/commit/3d92ac3289ece7339b14e453cc54ea72304b1a25))
* **session:** keep nested-workspace settings and refuse set-context outside a workspace ([0b40884](https://github.com/mnemcik/consigliere/commit/0b40884c57a7875ec9791263cc833d4f9cc7a8a4)), closes [#89](https://github.com/mnemcik/consigliere/issues/89)
* **session:** release claims on wrap, hand over on resume, exclude the caller in cg active ([a4a349d](https://github.com/mnemcik/consigliere/commit/a4a349df5d107015cf5c969d19bcb08c4c0be924)), closes [#112](https://github.com/mnemcik/consigliere/issues/112)
* **session:** serialise badge read-modify-writes with a per-session lock ([db5e1bc](https://github.com/mnemcik/consigliere/commit/db5e1bc021dad17e67939abde06882f28a79172e))
* **session:** use OS advisory locks instead of O_EXCL lock files ([5a502fe](https://github.com/mnemcik/consigliere/commit/5a502fe302eb18b22094814b5a5aba8c6c29f786))

## [1.19.0](https://github.com/mnemcik/consigliere/compare/v1.18.0...v1.19.0) (2026-09-25)


### Features

* **share:** add `cg share publish` ([#108](https://github.com/mnemcik/consigliere/issues/108)) ([1571109](https://github.com/mnemcik/consigliere/commit/15711097a3b481d6d77f1255bea3294fefe5807c))
* **share:** require the terminal review when a publish adds files ([#114](https://github.com/mnemcik/consigliere/issues/114)) ([a36af67](https://github.com/mnemcik/consigliere/commit/a36af67f31a9bbd616f6a00da13b725241edbdee))
* **share:** ship framework guidance for sharing projects ([#111](https://github.com/mnemcik/consigliere/issues/111)) ([69a78b2](https://github.com/mnemcik/consigliere/commit/69a78b24f4dee412506117f50adf341976428c0e))

## [1.18.0](https://github.com/mnemcik/consigliere/compare/v1.17.0...v1.18.0) (2026-09-25)


### Features

* **share:** configure sharing in .cg.json and add `cg share status` ([#106](https://github.com/mnemcik/consigliere/issues/106)) ([766170e](https://github.com/mnemcik/consigliere/commit/766170ec231f1d2faabc67dae6ef03d0fe6dc091))

## [1.17.0](https://github.com/mnemcik/consigliere/compare/v1.16.1...v1.17.0) (2026-09-25)


### Features

* **share:** add the project export core and `cg share export` ([#104](https://github.com/mnemcik/consigliere/issues/104)) ([30e43b8](https://github.com/mnemcik/consigliere/commit/30e43b8948cad84c5c11383a3f5f2e9a36b0fd68))
* **share:** scan exports for confidential content before writing ([#105](https://github.com/mnemcik/consigliere/issues/105)) ([43abaa6](https://github.com/mnemcik/consigliere/commit/43abaa67176472fa137da97cd90c9808bfec2a42))


### Bug Fixes

* **init:** ignore .claude/session-context/ in the workspace .gitignore ([#102](https://github.com/mnemcik/consigliere/issues/102)) ([d0972c1](https://github.com/mnemcik/consigliere/commit/d0972c19a4f631f44086d39cdd4eb4a3c31db937))

## [1.16.1](https://github.com/mnemcik/consigliere/compare/v1.16.0...v1.16.1) (2026-09-22)


### Bug Fixes

* **worktree:** exit 2 with a named cause when remove hits a dirty tree ([#100](https://github.com/mnemcik/consigliere/issues/100)) ([66c7940](https://github.com/mnemcik/consigliere/commit/66c79402ab8f52ed77b4fd4f174d7878e37fd424))

## [1.16.0](https://github.com/mnemcik/consigliere/compare/v1.15.0...v1.16.0) (2026-09-05)


### Features

* **sync:** hash note bodies, ship ai-instructions, normalise value case ([#95](https://github.com/mnemcik/consigliere/issues/95)) ([dadf8e2](https://github.com/mnemcik/consigliere/commit/dadf8e21b1170665ffb24d67eb294cb3a33e9f7d))

## [1.15.0](https://github.com/mnemcik/consigliere/compare/v1.14.1...v1.15.0) (2026-09-03)


### Features

* **meta:** read item metadata from YAML frontmatter or a Meta block ([#93](https://github.com/mnemcik/consigliere/issues/93)) ([8fc03ee](https://github.com/mnemcik/consigliere/commit/8fc03ee54ba84d249afe3f5f7984911ddfb95c34))

## [1.14.1](https://github.com/mnemcik/consigliere/compare/v1.14.0...v1.14.1) (2026-09-02)


### Bug Fixes

* resolve project folder slug from a file-targeted index link ([#91](https://github.com/mnemcik/consigliere/issues/91)) ([c98a10e](https://github.com/mnemcik/consigliere/commit/c98a10e4d546a754136a3feee93882ad50b0af07))

## [1.14.0](https://github.com/mnemcik/consigliere/compare/v1.13.0...v1.14.0) (2026-08-13)


### Features

* **area-rules:** document reverse lookup when no project slug matches ([#86](https://github.com/mnemcik/consigliere/issues/86)) ([9352cf3](https://github.com/mnemcik/consigliere/commit/9352cf3bad3b47058424888189e1e62f33f6084f))


### Bug Fixes

* **sync:** dry-run footer said apply was unimplemented ([#85](https://github.com/mnemcik/consigliere/issues/85)) ([7f7c3c2](https://github.com/mnemcik/consigliere/commit/7f7c3c24e2b9fd0e2eea264abe38b713fc5fe21c))

## [1.13.0](https://github.com/mnemcik/consigliere/compare/v1.12.1...v1.13.0) (2026-08-12)


### Features

* **wrap:** point wrap skill at cg worktree, ship resume.md template ([#83](https://github.com/mnemcik/consigliere/issues/83)) ([397467c](https://github.com/mnemcik/consigliere/commit/397467c1a78610d89a3eade285933bc63e7b670b))

## [1.12.1](https://github.com/mnemcik/consigliere/compare/v1.12.0...v1.12.1) (2026-07-03)


### Bug Fixes

* pin hook and statusLine command paths to $CLAUDE_PROJECT_DIR ([#78](https://github.com/mnemcik/consigliere/issues/78)) ([99f024d](https://github.com/mnemcik/consigliere/commit/99f024d4407a4e5d0144118c41f8437f7a596e03))

## [1.12.0](https://github.com/mnemcik/consigliere/compare/v1.11.0...v1.12.0) (2026-06-25)


### Features

* **init:** seed statuslineUpstream from the user's prior statusLine ([#76](https://github.com/mnemcik/consigliere/issues/76)) ([8ac61bc](https://github.com/mnemcik/consigliere/commit/8ac61bcc9827467a16bb9c41e6d73470f863090f))

## [1.11.0](https://github.com/mnemcik/consigliere/compare/v1.10.0...v1.11.0) (2026-06-18)


### Features

* **init:** embed wrap skill and install it via cg init ([#72](https://github.com/mnemcik/consigliere/issues/72)) ([92b94d0](https://github.com/mnemcik/consigliere/commit/92b94d0bd6234877e4d9098163f4f37c2e3123ac))

## [1.10.0](https://github.com/mnemcik/consigliere/compare/v1.9.0...v1.10.0) (2026-06-18)


### Features

* ship continuous-improvement + DRY meta-framework rules ([#66](https://github.com/mnemcik/consigliere/issues/66)) ([d13de1d](https://github.com/mnemcik/consigliere/commit/d13de1d612fa0ebaed10961a2495a41d58b22e9b))
* ship meta-framework workflow rules (insights review, next project, promote-to-area) ([#68](https://github.com/mnemcik/consigliere/issues/68)) ([6a25e47](https://github.com/mnemcik/consigliere/commit/6a25e4725038f8bbcbc82a902e4fc7ff04124f72))
* ship tooling-preferences rule + extend conventions (rank ownership, tag reuse) ([#69](https://github.com/mnemcik/consigliere/issues/69)) ([f85e8f4](https://github.com/mnemcik/consigliere/commit/f85e8f4f3077b9cdea75b0fd6b4978a6e9ca8ab1))


### Bug Fixes

* **worktree:** tolerate session slug as the land argument ([#70](https://github.com/mnemcik/consigliere/issues/70)) ([2f8fb0c](https://github.com/mnemcik/consigliere/commit/2f8fb0c6e8ebed9cb292f34da349817a6d68d879))

## [1.9.0](https://github.com/mnemcik/consigliere/compare/v1.8.0...v1.9.0) (2026-06-18)


### Features

* ship delta behavioural rules (parallel, api-contracts, bug-diagnosis, bulk-ops) ([#64](https://github.com/mnemcik/consigliere/issues/64)) ([ae83d52](https://github.com/mnemcik/consigliere/commit/ae83d52a74b6ec3741becef1a19ebac330fbc3a2))

## [1.8.0](https://github.com/mnemcik/consigliere/compare/v1.7.0...v1.8.0) (2026-06-17)


### Features

* ship decision/judgment behavioural rules in workspace CLAUDE.md ([#60](https://github.com/mnemcik/consigliere/issues/60)) ([9523418](https://github.com/mnemcik/consigliere/commit/9523418c295ad4adced6f5d153849a4c5639385d))
* ship evidence behavioural rules in workspace CLAUDE.md ([#62](https://github.com/mnemcik/consigliere/issues/62)) ([89cbf73](https://github.com/mnemcik/consigliere/commit/89cbf73236ec1d0567c15c08779207ff5e4303af))
* ship shared-state behavioural rules in workspace CLAUDE.md ([#63](https://github.com/mnemcik/consigliere/issues/63)) ([b3d2ed6](https://github.com/mnemcik/consigliere/commit/b3d2ed607f2461f77d427e7ec6d74a998e5fb28b))

## [1.7.0](https://github.com/mnemcik/consigliere/compare/v1.6.0...v1.7.0) (2026-06-17)


### Features

* automate releases with release-please + Conventional-Commits PR-title lint ([#58](https://github.com/mnemcik/consigliere/issues/58)) ([844f03b](https://github.com/mnemcik/consigliere/commit/844f03b56843896baaa245e2d5a91cfb704a2d01))

## [Unreleased]

## [1.6.0] - 2026-06-15

Named registries and fully-qualified extension names. A workspace can now consult
more than one extension registry — the public catalogue plus private,
org-internal ones — and installs name their source explicitly
(`cg extension install <registry>/<extension>`). **Breaking:** bare-name installs
(`cg extension install 1password`) are no longer accepted; use `cg/1password`.

### Added

- **Multiple named registries, fully-qualified install names.** A workspace can consult more than one extension registry — e.g. the public catalogue plus a private, org-internal one — declared in `.cg.json` under `registries` (a map of alias → source). Installs are now **always fully qualified**: `cg extension install <registry>/<extension>` (e.g. `cg/1password`). A bare name is a hard error. This is deliberate — bare-name resolution across an ordered list of registries (first-match-wins) is a dependency-confusion / name-shadowing vector; a fully-qualified name names exactly one source, so resolution is unambiguous and there are no precedence rules. Registry transport is auto-detected from the source: a raw HTTPS URL is fetched anonymously, while a git source (`git@…`, `ssh://…`, or a `.git` URL) is cloned over git's own auth and its root `index.json` read — so a **private** registry repo works over SSH. The built-in `cg` alias is immutable — it resolves to the public catalogue (`CONSIGLIERE_EXTENSIONS_REGISTRY` overrides it; otherwise `DefaultRegistryURL`) and is **not** overridable via `.cg.json`, so a committed or tampered config can't repoint `cg/<name>`. `cg init` seeds it for visibility. `.cg.json` `extensions[]` records the registry alias an extension was installed through. Unknown aliases are a hard error listing the configured registries.

### Changed

- `cg extension install <name>` → `cg extension install <registry>/<name>`. Existing public extensions install as `cg/<name>` (e.g. `cg extension install cg/1password`). Direct repo-URL / local-path installs are unchanged.

## [1.5.0] - 2026-06-15

Subdir-addressed extensions. Several extensions can now live in one git repo —
the Claude-marketplace shape — each in its own subdirectory, instead of requiring
a separate repo per extension. Single-repo extensions are unchanged; co-location
is purely additive.

### Added

- **Subdir-addressed extensions (monorepo support).** Several extensions can now live in one git repo, each in its own subdirectory — the Claude-marketplace shape — instead of requiring a repo per extension. A registry entry may carry an optional `path` (the subdir holding that extension's `cg-extension.json`), and `cg extension install <repo-url> --path <subdir>` installs a co-located extension directly. Single-repo extensions are unchanged: an absent `path` means the repo root. Each extension still gets its own name-keyed clone, so install/remove/update stay fully isolated between co-located siblings. For a subdir extension, `cg extension update` tracks the repo's default branch and takes the version from the manifest's own `version` field (a whole-repo git tag can't map to a single co-located extension); a single-repo extension still honors its latest tag. `.cg.json` records each extension's `path`. (gap-analysis DEC-010)

## [1.4.0] - 2026-06-14

The extension system. `cg` gains a pluggable, opt-in extension layer so users can
add workspace- or domain-specific behaviour (credential rules, backlog
standards, digests, drafting personas) without forking the framework or
hand-editing `CLAUDE.md`. Extensions are independent git repos with a
`cg-extension.json` manifest; the framework ships the mechanism — install,
contribution application, removal, update, and external-subcommand dispatch — and
a central registry. Distinct from `cg sync` (workspace *content*) and `cg update`
(the *binary*).

### Added

- **Extension system (`cg extension`).** Opt-in, pluggable workspace- or domain-specific behaviour without forking the framework. Each extension is a separate git repo with a `cg-extension.json` manifest (schema v1) declaring **contributions** across five points: `claude-md-sections` (inserted into the workspace `CLAUDE.md` under an `ext:<name>:section` marker namespace, distinct from `cg:section`/`user:section` so `cg sync` never touches them), `notes`, `templates`, `hooks` (bash wrappers registered into `.claude/settings.json`), and `subcommands` (external `cg-<name>` binaries). Subcommands:
  - `cg extension install <name|repo-url> [--ref]` — resolve a bare name against the central **registry** ([`mnemcik/cg-extensions-registry`](https://github.com/mnemcik/cg-extensions-registry)) or clone a git URL / local path directly; validate the manifest; apply all contributions; record the install.
  - `cg extension list [--json]`, `cg extension remove <name> [--purge]` (reverses every applied contribution via a per-workspace ledger; `--purge` also deletes the machine-shared clone), `cg extension update [<name>]` (fetch the latest tag or fast-forward; re-apply, reversing dropped contributions).
  - **External-subcommand dispatch** (git's `git foo` → `git-foo` pattern): `cg <verb>` runs an installed extension's `cg-<verb>` (or one on `$PATH`) when `<verb>` isn't a built-in; built-ins always win.
  - Clones live under `~/.config/consigliere/extensions/<name>/` (shared with the auto-update config root). Applied state is tracked per-workspace in `.cg/ext/<name>.json`; installed extensions are recorded in `.cg.json` (**schema v1.2**, `extensions[]`) so `cg init` re-installs a missing clone after a workspace is re-cloned to a new machine.
  - Contribution application is fully transactional: a failed install/update restores the workspace to its prior state. Design in [`docs/extensions.md`](docs/extensions.md); authoring guide in [`EXTENSIONS.md`](EXTENSIONS.md).

## [1.3.0] - 2026-06-13

Native workspace mechanics. The `cg` binary absorbs the worktree, session-hook,
push-policy, and audit helpers that consumer workspaces previously shipped as
bash scripts and Claude Code hooks — reimplemented in cross-platform Go (no
`jq`/`awk`/`stat`/`timeout`/`cksum`) — and `cg init` now wires them into Claude
Code via thin hook wrappers. Adds the additive `.cg.json` v1.1 config blocks.
Distinct from `cg sync` (workspace *content*) and `cg update` (the *binary*).

### Added

- **`cg init` installs the Claude Code hook integration.** A new `.claude/` tree ships with the framework and is installed on `cg init`: bash **wrappers** for the four hooks (`session-start-gate`, `mark-session-dirty`, `pull-latest-main`, `external-repo-push-policy`) and the status line, each delegating to the `cg` binary (DEC-004) and degrading to a no-op when `cg` isn't on `PATH`; a `settings.json` wiring them into `SessionStart`/`UserPromptSubmit`/`PostToolUse`/`PreToolUse` + `statusLine`; and an editable session-gate template under `.claude/cg/session-gate.md` that the generated `.cg.json` points `session.gateTemplate` at. **`cg init --force` rewrites the framework-owned wrappers and status line (with the executable bit) but never clobbers the user-owned `settings.json` or gate template.** This connects the worktree/session/push-policy subcommands to Claude Code, completing the bash-helper promotion.

- **`cg push-policy lookup` & `cg push-policy gate` — external-repo push-policy enforcement.** A new `internal/pushpolicy` package ports `lookup-push-policy.sh` and `external-repo-push-policy.sh`, split into a pure lookup and the hook body (consigliere-cg-subcommands DEC-002). `cg push-policy lookup <owner/repo>` prints the policy declared in the workspace's area "External Repos" tables — `direct`, `pr`, or `unknown` (undeclared, or conflicting declarations → fail closed). `cg push-policy gate` (PreToolUse) parses a Bash `git push` command, resolves the target repo's origin slug, and emits a Claude Code `permissionDecision`: `allow` for direct-push repos; for PR-only repos it denies broad pushes (`--all`/`--mirror`) and direct pushes to the default branch while allowing feature-branch pushes. Cross-platform Go (no `jq`/`awk`/`sed` command surgery). Lookup output verified against the shell original on the reference workspace.

- **`cg active`, `cg tags`, `cg colors check` — read-only workspace scanners.** Cross-platform Go ports of `active-projects.sh`, `area-tags.sh`, and `colors-check.sh` (no `jq`/`awk`/`stat`). `cg active [--slugs|--json]` lists projects with a live session, applying the liveness rule (dirty within `session.dirtyWindowMin`, clean within `session.activeWindowMin`). `cg tags` counts the free-form area tags from each area's `- **Tags:**` Meta line, most-used first. `cg colors check` reports badge-color assignments, items without a color, and duplicate colors across `projects/*/README.md` + `areas/*.md`, exiting non-zero when duplicates exist so it can gate a pre-commit hook. Output and exit codes verified against the shell originals on the reference workspace.

- **`cg session start-gate` & `cg session statusline` — the session text/badge hook bodies.** `start-gate` (UserPromptSubmit) emits the session-start reminder, suppressing it for slash commands and quick/throwaway prompts, appending a main-worktree warning when the session shares the main git index, and best-effort pruning stale badge files. Its wording is **config-driven** (gap-analysis DEC-001): a workspace points `session.gateTemplate` at a file it owns (tokens `{{session_id}}`, `{{badge_file}}`, `{{worktree_warning}}`), otherwise a framework-neutral default is used — so workspace-specific rule text never lives in the binary. `statusline` renders a colored `[area/project]` badge (format via `session.badgeFormat`) with a trailing red ● when the session is dirty, resolving the color from the project/area `**Color:**` field and falling back to a deterministic hash, and optionally wrapping an upstream status line (`session.statuslineUpstream`). Cross-platform Go (no `jq`/`awk`/`cksum`); the workspace-specific caveman badge is dropped (re-addable via a wrapper).
- **`cg session mark-dirty` & `cg session pull-latest` — first two Claude Code hook bodies.** A new `internal/session` package + `cg session` command group port the workspace's shell hooks to cross-platform Go (no `jq`/`stat`/`timeout`/`date`). `mark-dirty` (PostToolUse) flips `"dirty": true` in the per-session badge file `.claude/session-context/<id>.json`, preserving any other fields and ignoring writes to the badge file itself; it is a no-op when the file doesn't exist (tracking is opt-in). `pull-latest` (SessionStart) fast-forwards the main worktree's landing branch from origin — skipping unless that root is on the landing branch with a clean tree — and reports fetch failures, successful pulls, and divergence via a `{"systemMessage": …}` object (a bounded fetch timeout keeps it under the hook budget). Both are designed never to fail the session. Hooks ship as thin bash wrappers calling these (a later PR).

- **`cg worktree remove <slug> [--force]` — tear down a session worktree.** Ports `remove-session-worktree.sh`: removes the worktree and deletes its local branch, refusing (**exit 2**) when the branch has commits not yet landed on the landing branch unless `--force` (which discards them). Refuses to run from inside the worktree being removed; a missing worktree/branch is a no-op, not an error.
- **`cg worktree list` — inventory worktrees.** Lists every worktree of the repository as a table (SLUG, AHEAD, BRANCH, PATH), annotating session worktrees (branch with the configured prefix) with their slug and how many commits they are ahead of the local landing ref. Network-free: AHEAD is computed against the local remote-tracking ref (`?` when unavailable). Replaces ad-hoc `git worktree list --porcelain | awk` parsing.
- **`cg worktree land [<sha>] [--strategy …]` — land a session worktree's commits.** Ports `land-worktree-commit.sh`, run from inside the worktree. The default **`direct-to-main`** strategy pushes HEAD → `origin/<landingBranch>`; on a non-fast-forward rejection it fetches, rebases onto the landing branch, and retries (bounded), then asserts HEAD actually landed and prints the landed SHA. A rebase conflict leaves the rebase in progress and exits **3**. A detached HEAD is lazy-converted to `<branchPrefix><slug>` first; landing from a non-session branch is refused. The optional `<sha>` asserts that commit is reachable from HEAD before landing. The **`pr`** strategy (opt-in via `--strategy pr` or `.cg.json` `worktree.landingStrategy`) instead pushes the session branch and opens a pull request via `gh`, printing the PR URL. Preserves the shell helper's exit-code contract (1 usage, 3 conflict, 4 push-failed, 5 assertion-failed).
- **`cg worktree create <slug>` — per-session git worktrees (first slice of the bash-helper promotion).** Creates or idempotently reuses an ephemeral worktree for a session: a branch `<branchPrefix><slug>` (default prefix `session/`) in a sibling directory `<workspace-root>--<slug>`, branched off the landing ref `origin/<landingBranch>` (default `main`). Prints the worktree path to stdout so callers can `path=$(cg worktree create x) && cd "$path"`. Mirrors the four scenarios of the personal-workspace `create-session-worktree.sh` (fresh / reuse-clean / unlanded-blocks / orphan-branch-attach) and exits **2** when the branch or worktree has unlanded commits unless `--force` is given. A new `internal/gitx` package wraps the git CLI cross-platform (replacing the shell helpers' `git -C` + awk/grep parsing), and `main.go` now honors an exit-code contract carried on returned errors (`internal/cgerr`).
- **`.cg.json` v1.1 — optional `worktree`, `session`, and `pushPolicy` blocks.** Additive and fully backward-compatible: an absent or pre-1.1 `.cg.json` behaves exactly as before, since every field falls back to a binary-baked default. Documents the worktree settings consumed by `cg worktree`. Schema reference: [`docs/cg-subcommands.md`](docs/cg-subcommands.md).

### Changed

- CI now runs the test suite on **macOS as well as Linux**, so the git-integration tests exercise macOS's `/var → /private/var` symlinks (which the worktree path matching canonicalizes).

## [1.2.0] - 2026-06-12

Binary auto-update. `cg` can now keep itself current — manual `cg update check` /
`upgrade`, a detached background freshness check, and a warn-only gate for major
(breaking) releases. Auto-update activates for installs running **v1.2.0 or
later** (it ships *in* this release, so it can't pull this release onto an older
binary — upgrade once via `install.sh` / `brew` / `cg update upgrade`, and it's
automatic from here on). Distinct from `cg sync`, which reconciles workspace
*content*; `cg update` replaces the *binary*.

### Added

- **`cg update check` — binary update discovery (first slice of the auto-update subsystem).** Reports whether a newer `cg` release is available by querying the public GitHub Releases API anonymously (no `gh` or auth token required) and comparing the latest tag to the running version with proper semver ordering. Development builds (`dev`, dirty `git describe`) are detected and skip the check. A failed check (offline, GitHub unreachable) prints a notice and exits zero — it never fails the command. Discovery, semver comparison, and state-file paths live in a new pure, unit-tested `internal/autoupdate` package; the GitHub API base URL and target repo are overridable via `CONSIGLIERE_GITHUB_API_BASE` / `CONSIGLIERE_AUTO_UPDATE_REPO`. Groundwork for `cg update upgrade` (in-place self-replace) and the background freshness check in follow-up PRs.
- **`cg update upgrade` — in-place self-replace.** Downloads the platform release archive from GitHub, verifies its SHA-256 against the release `checksums.txt` (same artifact `install.sh` uses), extracts the `cg` binary, and atomically replaces the running executable via `minio/selfupdate` (rolls back on any failure, so a botched download never leaves a broken binary). **Homebrew and other non-`install.sh` installs are never self-replaced** — `cg` detects how it was installed (via `installed.json`'s `method`, falling back to a Homebrew-prefix path check) and points the user at `brew upgrade --cask cg` or the installer one-liner instead, so it can't corrupt a package manager's bookkeeping. Asset downloads honor `CONSIGLIERE_GITHUB_DOWNLOAD_BASE` for testing/forks.
- **Background update check.** On each meaningful `cg` run, a detached background worker checks GitHub for a newer release at most once every 24h (debounced) and, for `install.sh`-managed installs, auto-installs it; the next `cg` run prints a one-line `✅ cg updated to vX` notice. The worker is fully detached (own session, stdio closed) and self-throttled by a pidfile lock with stale-takeover, so it never blocks or breaks the user's command — all failures are swallowed to an `autoupdate.log`. Opt out with `--no-auto-update` (this run), `CONSIGLIERE_AUTO_UPDATE=0` (disable the worker), or `CONSIGLIERE_NO_UPDATE_NOTICE=1` (silence notices). The background check is skipped for dev builds and for the `version`/`help`/`update` commands. State lives under `${XDG_CONFIG_HOME:-$HOME/.config}/consigliere/`.
- **Major-version gate.** The background worker **never auto-installs a major (breaking) release** — instead it records a marker and every subsequent `cg` run shows a persistent, warn-only two-line notice pointing at the changelog. Minor/patch releases still auto-install. Resolve the notice with `cg update upgrade` (installs the latest with explicit consent), `cg update snooze --major` (silence for 7 days), or `cg update ignore --major` (permanently dismiss until a *newer* major appears). The marker auto-clears once the installed version reaches or passes the flagged major.
- Auto-update design + state-file reference documented in [`docs/auto-update.md`](docs/auto-update.md); README gains a "Staying up to date" section and a Go Report Card badge.

## [1.1.0] - 2026-06-11

### Added

- **Load-on-demand pattern + the first framework note (`claude-md-hygiene`).** `cg init` now ships `notes/claude-md-hygiene.md` — the extract-vs-inline discipline for editing CLAUDE.md — as a managed artifact (copied into the workspace and registered in `.cg/manifest.json`, so `cg sync` keeps it current). A new `cg:section:claude-md-hygiene` block in the embedded workspace `CLAUDE.md` is the pointer-style rule that loads the note on demand: a short trigger + the every-session-vs-trigger-only test + the note path, instead of inlining the full procedure. This establishes the load-on-demand convention the framework's larger rules will be refactored onto (one section per follow-up PR), keeping the always-loaded prompt lean. First exercise of the framework-notes machinery shipped in the workspace-sync foundation (the embed `notes/` tree was empty until now).
- **`/cg-sync` skill — the judgment half of workspace sync.** `cg init` now installs a `/cg-sync` Claude Code slash command alongside `/cg-init` and `/match-project`. It runs `cg sync`, then does what the deterministic command can't (workspace-sync DEC-004): reviews the incoming framework rules against the user's own `user:section` rules for **semantic contradictions**, surfaces each conflict with a recommendation before applying, runs `cg sync --apply` for the safe changes, and walks the user through each drifted artifact (keep-mine / take-theirs / reconcile) — reminding them that moving an override into a `user:section` makes it survive future syncs.
- **`cg sync` — workspace content reconciliation.** New command that classifies every framework-managed artifact (CLAUDE.md `cg:section` blocks and framework notes) by comparing three content hashes: what's on disk, what the manifest recorded `cg` last wrote, and what the current binary ships. Each artifact is labelled **up-to-date**, **updatable** (untouched by the user, framework changed — safe to auto-apply), **drifted** (user-edited — never clobbered), **new**, **removed**, or **missing**. Without flags `cg sync` is a dry run that prints a grouped report and writes nothing. With **`--apply`** it updates the untouched framework sections (in place, preserving sentinels) and notes (whole-file), inserts new ones, updates the manifest hashes for what it wrote, and bumps the recorded framework version — but **never touches a drifted (user-edited) artifact**; those are reported for the user (or the `/cg-sync` skill) to resolve. Apply is idempotent: a second run finds everything up to date. The deterministic classifier lives in a new pure, fully-unit-tested `internal/sync` package; `manifest` gained `ReplaceSection`/`AppendSection` for in-place section editing. A round-trip test exercises the full vN→vN+1 upgrade (changed/new/drifted sections and notes). Workspace-sync DEC-004/DEC-005.
- **Workspace-sync manifest foundation.** `cg init` now writes `.cg/manifest.json` recording every framework-managed `CLAUDE.md` section (by sentinel id) with a SHA-256 content hash, plus the framework version. This is durable, committed workspace state (not gitignored) that a future `cg sync` will use to upgrade workspace *content* in place — auto-updating untouched framework sections, never clobbering ones the user edited. A new internal `manifest` package parses `cg:section` blocks (ignoring user-owned `user:section` blocks) and reads/writes the manifest. The two-zone ownership contract and the `cg sync` (content) vs `cg update` (binary) boundary are documented in `docs/workspace-sync.md`. Existing workspaces are unaffected until re-initialized or synced; `notes` tracking is seeded empty and populated by the load-on-demand work.
- **Workspace-sync manifest now tracks framework notes.** `cg init` copies every framework note shipped under the embed tree's `notes/` directory into the workspace's `notes/` (skip-if-exists, like `CLAUDE.md`) and registers each in `.cg/manifest.json` under `notes` with a SHA-256 content hash, keyed by portable forward-slash workspace-relative path. The copied set mirrors the registered set exactly, so every manifest note record has a backing file on disk. A new `manifest.NotesFromFS` walks a notes tree and hashes each file, skipping directories and dotfiles — so the `.gitkeep` that keeps the otherwise-empty framework-notes directory present in the embed tree is never registered or copied. No user-facing change yet: the framework ships no notes today, so `notes` stays `{}` until the load-on-demand work populates the embed tree, at which point the records light up with no further `cg init` changes.
- `cg init --wizard` / `-i` — interactive setup walkthrough built on `charmbracelet/huh`. Collects name/role/responsibilities (written into `PROFILE.md`), an optional first area (slug, name, tags, overview — written to `areas/<slug>.md` and linked from `areas/INDEX.md`), and confirms `git init` + slash-command install. TTY-only; errors cleanly when stdin isn't a terminal. Non-interactive `cg init` behavior is unchanged.
- `cg --version` / `cg -v` root flags — identical output to `cg version` (`cg version <semver>`). The existing `cg version` subcommand is unchanged.
- **Pull Request Review Loop** rule shipped in the embedded workspace `CLAUDE.md` (new section `pr-review-loop`, delimited by `<!-- cg:section:start=pr-review-loop -->` / `<!-- cg:section:end=pr-review-loop -->`). Defines the post-`gh pr create` autoloop: fetch CI + inline + issue + review comments; for each comment either fix in a follow-up commit, reply with reasoning, or escalate to the user; re-run the fetch after each push; exit when all CI is green and every comment has been addressed. Explicitly prohibits silent resolution, amending review-branch commits, and dismissing bot reviews by default. Covers both human and bot reviewers (CodeRabbit, Copilot, dependabot).

### Changed

- **`area-rules` section refactored to load-on-demand (PR7 of the load-on-demand track — final refactor).** The full area rules (multi-area items, creating an area, the `Last reviewed` freshness check), the project-linking rule, and the external-repo → area lookup moved out of the always-loaded workspace `CLAUDE.md` into a new framework note `notes/area-rules.md` (a managed artifact). The `cg:section:area-rules` block is now a pointer: the "every item needs an `Areas:` field / read the area first" headline inline, the detail behind the note. Pure relocation — no behaviour change. Completes the load-on-demand track: six framework rules now load on demand, with `claude-md-hygiene` as the seventh note.
- **`pr-review-loop` section refactored to load-on-demand (PR6 of the load-on-demand track).** The fetch probes, the per-comment fix/reply/escalate taxonomy, the CI-failure handling, the guardrails, and the session-end `/schedule` handoff moved out of the always-loaded workspace `CLAUDE.md` into a new framework note `notes/after-pr-checks.md` (a managed artifact). The `cg:section:pr-review-loop` block is now a pointer: the "MUST enter the loop" rule + the bot/silent-dismissal headline inline, the procedure + guardrails behind the note. Pure relocation — no behaviour change — trimming the always-loaded prompt by ~30 lines.
- **`session-end` section refactored to load-on-demand (PR5 of the load-on-demand track).** The two step-by-step session-end capture procedures — Notes (category + tags + INDEX) and Insights (drafts) — moved out of the always-loaded workspace `CLAUDE.md` into a new framework note `notes/session-end-capture.md` (a managed artifact). The `cg:section:session-end` block is now a pointer: the trigger + the "insights are drafts only" CRITICAL rule inline, the procedures behind the note. Pure relocation — no behaviour change — trimming the always-loaded prompt by ~20 lines.
- **`idea-workflow` section refactored to load-on-demand (PR4 of the load-on-demand track).** The idea→project lifecycle steps and the status vocabulary moved out of the always-loaded workspace `CLAUDE.md` into a new framework note `notes/idea-to-project-workflow.md` (a managed artifact). The `cg:section:idea-workflow` block is now a pointer: a one-line trigger inline, the lifecycle + status detail behind the note. Pure relocation — no behaviour change.
- **`information-propagation` section refactored to load-on-demand (PR3 of the load-on-demand track).** The trigger list, the step-by-step propagation procedure, and the new-information-type → what-to-update lookup table moved out of the always-loaded workspace `CLAUDE.md` into a new framework note `notes/information-propagation.md` (a managed artifact). The `cg:section:information-propagation` block is now a pointer: the trigger summary + the "this is not optional" headline inline, the detail behind the note. Pure relocation — no behaviour change — trimming the always-loaded prompt by ~30 lines.
- **`project-structure` section refactored to load-on-demand (PR2 of the load-on-demand track).** The full Project Structure mechanics — the standard/optional file tables, the rules for working with project files, the new-project workflow, and the per-session update checklist — moved out of the always-loaded workspace `CLAUDE.md` into a new framework note `notes/project-structure.md` (a managed artifact, like `claude-md-hygiene`). The `cg:section:project-structure` block is now a pointer: the one-line folder/four-files overview plus the two load-bearing every-session rules (read `README.md` first; keep files current) inline, with the detail behind the note. Pure relocation — no behaviour change — trimming the always-loaded prompt by ~45 lines.
- **Workspace CLAUDE.md template — two-zone ownership split finalized.** The embedded workspace `CLAUDE.md` now has zero orphan content between zones (workspace-sync DEC-002): the framework intro paragraph is wrapped in a new `cg:section:start=intro` block so `cg sync` keeps the contract description current, and the dead `<!-- cg:version=1.0.0 -->` marker was removed — no Go code read it, and the framework version is now owned authoritatively by `.cg/manifest.json` (`frameworkVersion`) and `.cg.json` (workspace-sync DEC-003). A new test (`TestEmbeddedCLAUDEHasNoOrphanContent`) enforces the contract: every non-blank line outside the H1 title must sit inside a `cg:section` or `user:section` block, with no nested or unclosed zones.
- **Area taxonomy: free-form tags replace category enum.** Area files now carry a `Tags:` field (comma-separated, multi-valued, normalized to lowercase) instead of a binary `Category: Service/System | Practice/Platform` choice. `areas/INDEX.md` is now a single flat table with a Tags column instead of two category-split tables. Rationale: the category split forced blurry areas into arbitrary buckets, read enterprise-flavored (poor fit for personal-project workspaces), and was inconsistent with how ideas already use free-form tags. The wizard's category-select step is replaced by a free-text tag input. Existing workspaces need a manual migration (add `Tags:` lines to area frontmatter; flatten `areas/INDEX.md`) since there is no automated migrator in this release.

### Migration

- **Existing workspaces pick up the seven framework notes and the slimmed `CLAUDE.md` sections by running `cg sync --apply`** (or the `/cg-sync` skill). Because the notes ship as managed artifacts and the refactors are pure relocations, `cg sync` auto-applies the new notes plus every framework section you haven't hand-edited; any section you *have* edited is reported as **drifted** and left untouched for you to reconcile (keep-mine / take-theirs / move your override into a `user:section` so it survives future syncs). No content is lost — the relocated rules are identical, just loaded on demand. Re-running `cg init` in a fresh workspace gets the new layout directly.

## [1.0.1] - 2026-04-23

Distribution-only release — no Go code changes vs `v1.0.0`. Ships the public-release hygiene + install infrastructure.

### Added

- `SECURITY.md` — vulnerability disclosure via GitHub Security Advisories
- `CODE_OF_CONDUCT.md` — Contributor Covenant 2.1
- `.github/dependabot.yml` — weekly updates for `gomod` and `github-actions`
- `.github/ISSUE_TEMPLATE/config.yml` — disables blank issues, surfaces the security contact
- README maturity + project docs sections
- `install.sh` — one-liner installer for Linux/macOS: platform detection, checksum verification, state file at `${XDG_CONFIG_HOME:-$HOME/.config}/consigliere/installed.json`, supports `--tag`, `--dir`, `--force`, `CG_INSTALL_TAG`, `CG_INSTALL_DIR`
- Homebrew tap (`mnemcik/homebrew-tap`) — `brew install mnemcik/tap/cg`. GoReleaser publishes a Homebrew Cask on each release (removes macOS quarantine xattr on install). `skip_upload: auto` keeps the tap pointer stable across prerelease tags.

### Changed

- `CONTRIBUTING.md` — Go toolchain requirement aligned with `go.mod` (1.25+); added PR submission guidance
- README — Claude Code slash-command section rewritten to reflect the actual `cg init` install path (the `.claude-plugin/` marketplace approach was abandoned in v1.0); install section re-ordered around Homebrew + `install.sh` as the recommended paths
- Issue and PR templates — clarified requested environment info and linked to `CONTRIBUTING.md`

## [1.0.0] - 2026-04-03

### Added

- `cg init` command — bootstrap a Consigliere workspace with embedded templates
- `cg match` command — deterministic keyword-based project matching
- `cg status` command — workspace overview (project/area/idea/note counts)
- `cg version` command — print installed version
- Full template set: projects, ideas, notes, insights, areas, subagent briefings
- Framework CLAUDE.md with sentinel-delimited sections (`cg:section` / `user:section`)
- `.cg.json` workspace identity file
- Claude Code plugin skills (`/cg-init`, `/match-project`) as thin CLI wrappers
- CI pipeline with golangci-lint and tests
- GoReleaser configuration for cross-platform builds
