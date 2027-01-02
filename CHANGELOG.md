# Changelog

## [0.4.0](https://github.com/KevinBonnoron/melody-manager/compare/v0.3.0...v0.4.0) (2027-01-02)


### Features

* **ask-melody:** chat and act on recommendations in the terminal player ([14f1c28](https://github.com/KevinBonnoron/melody-manager/commit/14f1c282eb5a51b02fa20ffdb0bc30ac3cc5a645))
* **ask-melody:** configure an optional assistant and start a conversation after consent ([5db3249](https://github.com/KevinBonnoron/melody-manager/commit/5db324957605139afdea77c48eaba09371c49414))
* **ask-melody:** connect an instance-wide OpenRouter account from settings ([f4634ec](https://github.com/KevinBonnoron/melody-manager/commit/f4634ecc1d9b6beeec526a61f8e120d42b203385))
* **ask-melody:** control live playback and rate the intended track on web and CLI ([9673b0d](https://github.com/KevinBonnoron/melody-manager/commit/9673b0dcc7e77860a4cb0884febf96fce64e870e))
* **ask-melody:** explore listening stats and build playlists from the library ([87ab7c8](https://github.com/KevinBonnoron/melody-manager/commit/87ab7c81a316cbd4c72a247ae2cf5ab6c777fc2f))
* **ask-melody:** search connected sources and preview tracks before import ([3781b4d](https://github.com/KevinBonnoron/melody-manager/commit/3781b4d8cede278edc6bbebc7208432fe5632027))
* **ask-melody:** search with native tools and confirm library and app actions ([c81e3d1](https://github.com/KevinBonnoron/melody-manager/commit/c81e3d149c4484f4b7898558639315d3f9a1ebc3))
* **ask-melody:** surface the assistant and apply theme suggestions in the web player ([8b74f95](https://github.com/KevinBonnoron/melody-manager/commit/8b74f956e4396226f75c9ae600f8596812451ca7))
* **ask-melody:** test, switch and pause the instance AI service in settings ([e591f37](https://github.com/KevinBonnoron/melody-manager/commit/e591f37076f949156fe7877b24fe9ad211cfba4c))
* **client:** group history and stats under Activity and move Shares to the account menu ([c6a2141](https://github.com/KevinBonnoron/melody-manager/commit/c6a214107e90cffb3f3f6bb28510613dd61f5326))
* **client:** redesign profile settings and add four interface themes ([9a3894c](https://github.com/KevinBonnoron/melody-manager/commit/9a3894c7d500d61eb3c34d106812d29c731428c4))
* **client:** unify editing in reusable form sheets ([876468c](https://github.com/KevinBonnoron/melody-manager/commit/876468cd16e39e5088afa51230c7964122d0402c))
* install Melody Manager from the project website ([67b1319](https://github.com/KevinBonnoron/melody-manager/commit/67b13194f0681e35d7e1dda81fbe6ba3d65db8f6))
* manage the queue with drag and drop, play next and save as playlist ([#218](https://github.com/KevinBonnoron/melody-manager/issues/218)) ([7de96c1](https://github.com/KevinBonnoron/melody-manager/commit/7de96c19ec12c87a56f167f6d26d5fed0e7955eb)), refs [#31](https://github.com/KevinBonnoron/melody-manager/issues/31)
* normalize playback loudness across tracks ([#216](https://github.com/KevinBonnoron/melody-manager/issues/216)) ([f7428ee](https://github.com/KevinBonnoron/melody-manager/commit/f7428eec3a6241a9c02a9f2c1fe1bb8a5e5155d4))
* shuffle play albums, playlists and artists ([#217](https://github.com/KevinBonnoron/melody-manager/issues/217)) ([e3e0b28](https://github.com/KevinBonnoron/melody-manager/commit/e3e0b28e9cb849f4909e0ef5385a7174d1a87a87))
* sign in through an OpenID Connect provider ([5b8da30](https://github.com/KevinBonnoron/melody-manager/commit/5b8da30b883d3cedfdb145ea3b468e79b830ae38))


### Bug Fixes

* align yt-dlp EJS and exclude channels from YouTube track search ([d24b779](https://github.com/KevinBonnoron/melody-manager/commit/d24b7798f89c013e5c691846d2c9b396f4a14961))
* **cli:** distinguish n and p taps from held keys across terminals ([4b48f70](https://github.com/KevinBonnoron/melody-manager/commit/4b48f70b8dbfae543530acc470a8957773382690))
* **client:** align album download indicators and group queue controls ([e5580c5](https://github.com/KevinBonnoron/melody-manager/commit/e5580c5c879734e26d43071c88be145c20508b53))
* **client:** stop counting a track as finished when it replaces another ([79eb8a7](https://github.com/KevinBonnoron/melody-manager/commit/79eb8a70ab01d9e0f4cef1870522cd74ecd7fa7e))
* **search:** show every source query and offer imports only for supported results ([6b4f25a](https://github.com/KevinBonnoron/melody-manager/commit/6b4f25aa9d5c8d1dd65d40f896d56e2be7dbd130))
* **server:** update yt-dlp and run YouTube's challenges with Deno ([#229](https://github.com/KevinBonnoron/melody-manager/issues/229)) ([6e9f1d1](https://github.com/KevinBonnoron/melody-manager/commit/6e9f1d119cae361cabaf1ca5146d20a2258c8dab))

## [0.3.0](https://github.com/KevinBonnoron/melody-manager/compare/v0.2.0...v0.3.0) (2026-12-18)


### Features

* **api:** exchange one-time CLI pairing codes for independent sessions ([40046d4](https://github.com/KevinBonnoron/melody-manager/commit/40046d46f4e4ac26da89fbe3c7711f5f55f0a335))
* **client:** approve terminal sign-ins from the browser ([578a913](https://github.com/KevinBonnoron/melody-manager/commit/578a913f198810860d722052e7463b1a6048d480))
* **cli:** group sign-in, status and logout under melody auth ([4f72ffd](https://github.com/KevinBonnoron/melody-manager/commit/4f72ffd19e3985f2f9b0595da03fae6ffc7ea791))
* **cli:** preview seeking while holding track keys on supported terminals ([d3031e9](https://github.com/KevinBonnoron/melody-manager/commit/d3031e9a025fb8a2ea070eb1975647bbc82e72fb))
* **cli:** redesign the terminal player with Bubble Tea v2 ([1babe25](https://github.com/KevinBonnoron/melody-manager/commit/1babe25bd2a04796bd7690b7595fc96b31a04b6b))
* keep the language on the account ([3eb4fea](https://github.com/KevinBonnoron/melody-manager/commit/3eb4fea306b0fd416abe36f5f39113c2d85639d1)), closes [#81](https://github.com/KevinBonnoron/melody-manager/issues/81)
* keep the theme and accent on the account, not in the browser ([9c23197](https://github.com/KevinBonnoron/melody-manager/commit/9c23197e77a12f715cc97c7d068a802a8cf5c4d2)), closes [#81](https://github.com/KevinBonnoron/melody-manager/issues/81)


### Bug Fixes

* **client:** finish signing out before the revoked stream moves the page ([c4e1e7f](https://github.com/KevinBonnoron/melody-manager/commit/c4e1e7f932346979af4d63b13430fd79d78eceb1))
* **client:** make switching the search scope cheap ([e4e93a1](https://github.com/KevinBonnoron/melody-manager/commit/e4e93a136b78819c343941c2442861946b9bbbbb))
* **client:** no focus rectangle when clicking a chart ([1b7658a](https://github.com/KevinBonnoron/melody-manager/commit/1b7658a2fab9f4e4a8eb33f42e010c4dca927e05)), closes [#179](https://github.com/KevinBonnoron/melody-manager/issues/179)
* **client:** one provider palette for badges, chips and filters ([2d37aea](https://github.com/KevinBonnoron/melody-manager/commit/2d37aeacee33dbbdd5c47fd511a5b7c4f097e15f)), closes [#186](https://github.com/KevinBonnoron/melody-manager/issues/186)
* **client:** reserve the preview slot on search results that cannot be previewed ([fc75057](https://github.com/KevinBonnoron/melody-manager/commit/fc75057364663e859a305a443bd06c6c09df4b73)), closes [#185](https://github.com/KevinBonnoron/melody-manager/issues/185)
* **client:** show on a playlist card that the playlist is playing ([ddf6e3b](https://github.com/KevinBonnoron/melody-manager/commit/ddf6e3be2acefb7543361b70a85621d499bd3a26)), closes [#178](https://github.com/KevinBonnoron/melody-manager/issues/178)
* **server:** draw the continuation from tracks that are not ignored ([53f0758](https://github.com/KevinBonnoron/melody-manager/commit/53f07587a4f797cf9a4d337be0c47b7e413be17b)), closes [#204](https://github.com/KevinBonnoron/melody-manager/issues/204)
* **server:** keep yt-dlp and source streams off private addresses ([68ec059](https://github.com/KevinBonnoron/melody-manager/commit/68ec059fb62ceee3e905de500feefe5eb9cb3a00)), closes [#92](https://github.com/KevinBonnoron/melody-manager/issues/92)
* **server:** leave ignored tracks out of a list handed over to play ([ebf7763](https://github.com/KevinBonnoron/melody-manager/commit/ebf7763c05071a86e384febed966401e5898c7d2)), closes [#204](https://github.com/KevinBonnoron/melody-manager/issues/204)
* **server:** leave ignored tracks out of the continuation in one clause ([55e8bed](https://github.com/KevinBonnoron/melody-manager/commit/55e8bed2d468fd6e2f806f68561d57ef502bfd8d)), closes [#204](https://github.com/KevinBonnoron/melody-manager/issues/204)
* **server:** run yt-dlp in a network namespace when the system allows it ([7b0e9a4](https://github.com/KevinBonnoron/melody-manager/commit/7b0e9a4ed29c46f48754a89aa0997c4296fbc8a0)), closes [#92](https://github.com/KevinBonnoron/melody-manager/issues/92)
* **server:** skip a track as soon as it is ignored ([8295869](https://github.com/KevinBonnoron/melody-manager/commit/82958696c7df7cd4f886cb6fd4701f4e9551cd77)), closes [#204](https://github.com/KevinBonnoron/melody-manager/issues/204)

## [0.2.0](https://github.com/KevinBonnoron/melody-manager/compare/v0.1.0...v0.2.0) (2026-12-11)


### Features

* **client:** edit the library from an inspector and select items in bulk ([f73519f](https://github.com/KevinBonnoron/melody-manager/commit/f73519f6aaf5bed0a9b5303eb1c2acea9581de5b)), closes [#30](https://github.com/KevinBonnoron/melody-manager/issues/30)
* **server:** edit albums, tracks and artists in bulk ([12bfe8b](https://github.com/KevinBonnoron/melody-manager/commit/12bfe8b04071337c9588ac99c754e92756b41edd)), closes [#30](https://github.com/KevinBonnoron/melody-manager/issues/30)
* **server:** find artwork in several sources and fill in what is missing ([c3c55e7](https://github.com/KevinBonnoron/melody-manager/commit/c3c55e7c4ca2e80d2ed85bb412047d6774eb2085)), closes [#30](https://github.com/KevinBonnoron/melody-manager/issues/30)
* **server:** number tracks cut from a video and Spotify tracks ([06f20c8](https://github.com/KevinBonnoron/melody-manager/commit/06f20c8814c5961b55d60fc5efe6ff6260ee4cb1)), closes [#30](https://github.com/KevinBonnoron/melody-manager/issues/30)
* **ui:** add a popover and a dash for partly checked boxes ([3a6d7dd](https://github.com/KevinBonnoron/melody-manager/commit/3a6d7ddc5c37638f72a6327aca904c3b4a408442))


### Bug Fixes

* **server:** decide resync ties from one assignment ([fcd6b0c](https://github.com/KevinBonnoron/melody-manager/commit/fcd6b0cc4b75bae2ade430b8b28dfec965627e80))
* **server:** guard publications against dangling links and foreign backups ([5f8e0e2](https://github.com/KevinBonnoron/melody-manager/commit/5f8e0e2811bb5a9e9a72b6f9141cad53c4bacafe))
* **server:** harden scan admission and staged publication ([f31dddb](https://github.com/KevinBonnoron/melody-manager/commit/f31dddba3218906f507c61da68ac93d4242ec98e))
* **server:** judge resync ties by the whole alternate assignment ([5372fe6](https://github.com/KevinBonnoron/melody-manager/commit/5372fe6e6774a55f7f2afa9682434ba732668217))
* **server:** never cache a waveform or conversion of a replaced file ([77753cc](https://github.com/KevinBonnoron/melody-manager/commit/77753cc9fcfcc00d98ac6ce8fb715e33dd8691ea))
* **server:** preserve library state during concurrent edits ([75011b1](https://github.com/KevinBonnoron/melody-manager/commit/75011b1bf99e8bf474d99f58fd26311649de5747))
* **server:** preserve projected playback and recut publication ([56436ab](https://github.com/KevinBonnoron/melody-manager/commit/56436ab06a5af086525e78621f4cab2722bbb9db))
* **server:** release watched paths before fetching artwork ([9fd5f86](https://github.com/KevinBonnoron/melody-manager/commit/9fd5f86e7bbb26ffbda7a763202969f5f6fa74b4))
* **server:** report unattempted recuts next to earlier resync skips ([d5a98a6](https://github.com/KevinBonnoron/melody-manager/commit/d5a98a6161a04149c8727b604e67ce1408456835))
* **server:** rescan dangling links when the layout changed before publication ([7aba547](https://github.com/KevinBonnoron/melody-manager/commit/7aba547a86edfbac03de4435d625034fab76490e))
* **server:** scope shared waveform checks to the playback layout ([bfb9c60](https://github.com/KevinBonnoron/melody-manager/commit/bfb9c6003163ecf72eaf995c008c09713b125d62))
* **server:** share and bound waveform validations of local files ([4b6c04b](https://github.com/KevinBonnoron/melody-manager/commit/4b6c04b815c9c53ce1bb88b969d84ffd9d8a7de9))
* **server:** stop folder moves whose source cannot be inspected ([d4cc81b](https://github.com/KevinBonnoron/melody-manager/commit/d4cc81b532c5103f91457c46443fe864338106d4))
* **server:** walk playback roots for dangling links outside the edit lock ([104eade](https://github.com/KevinBonnoron/melody-manager/commit/104eade74cdcb2f816c33fedc7197c826fc367b6))

## [0.1.0](https://github.com/KevinBonnoron/melody-manager/compare/v0.0.5...v0.1.0) (2026-12-04)


### Features

* **admin:** let administrators create user accounts ([8f81a73](https://github.com/KevinBonnoron/melody-manager/commit/8f81a7347abac09ccc4cb83c0cff8c56c1945e96))
* **albums:** import lone videos as singles, type releases and regroup tracks ([#141](https://github.com/KevinBonnoron/melody-manager/issues/141)) ([aa59cd9](https://github.com/KevinBonnoron/melody-manager/commit/aa59cd934c38b7423a22891e6b029c430eaf50d1))
* **encore:** keep one playlist per year, with its own cover, and jump between slides ([dc36f72](https://github.com/KevinBonnoron/melody-manager/commit/dc36f720789dd836a9f7db612f342fd6f13ba642))
* **encore:** open the year's playlist once it exists, and go to it when saved ([8fde6ef](https://github.com/KevinBonnoron/melody-manager/commit/8fde6ef920bbe09154f9f6e560b9147554aafc56))
* **encore:** replay the year in music ([db2fd1c](https://github.com/KevinBonnoron/melody-manager/commit/db2fd1ca0addd76e20db9e39df7c8fc331e9c54f))
* **player:** show a device still loading as loading on the others ([c2f742c](https://github.com/KevinBonnoron/melody-manager/commit/c2f742c52e3ae48eed4f52826fa7f23463b7f876))


### Bug Fixes

* **admin:** require the password confirmation before creating a user ([a89db49](https://github.com/KevinBonnoron/melody-manager/commit/a89db493be0d90698c09220d4a4d49d2bcc2d146))
* **admin:** surface email validation errors when creating a user ([331fe2c](https://github.com/KevinBonnoron/melody-manager/commit/331fe2ced61b9718b9ac046ae1c61137dfa514d1))
* **albums:** pause and resume playback from the album card ([df7d002](https://github.com/KevinBonnoron/melody-manager/commit/df7d0025b32dc6099739661f26fa5478b9d3730c)), closes [#80](https://github.com/KevinBonnoron/melody-manager/issues/80)
* **android:** keep playback alive on the lock screen ([#139](https://github.com/KevinBonnoron/melody-manager/issues/139)) ([675d66a](https://github.com/KevinBonnoron/melody-manager/commit/675d66afc9ae5c3b08126f67b05c057ee331d0cc))
* **android:** ship the media session plugin again, with Capacitor in the client ([ffef5fc](https://github.com/KevinBonnoron/melody-manager/commit/ffef5fc66034dc95fe33d090a466f0cda6180655))
* **app:** keep the offline cache out of the app shells ([7aafc61](https://github.com/KevinBonnoron/melody-manager/commit/7aafc611960167a578b2bb1166c4fa3bfabbca9c))
* **config:** keep provider config and settings in memory instead of polling them ([df3a8fc](https://github.com/KevinBonnoron/melody-manager/commit/df3a8fc4b370ebe47a6cc53d7e88f8398b97faf4)), closes [#97](https://github.com/KevinBonnoron/melody-manager/issues/97)
* **devices:** stop re-asking for the stream once the session has ended ([#140](https://github.com/KevinBonnoron/melody-manager/issues/140)) ([80e9ea3](https://github.com/KevinBonnoron/melody-manager/commit/80e9ea361cf6e33474671214bdae54275b53cba6))
* **encore:** find, create and mark the year's playlist in one transaction ([954f3e8](https://github.com/KevinBonnoron/melody-manager/commit/954f3e8aad4bd3cb16eeeedc0b89f69b6683e139))
* **encore:** saving the year's playlist again puts it back in the library ([1c53718](https://github.com/KevinBonnoron/melody-manager/commit/1c53718ccb28d474cf7ff5197b2c0756092980ce))
* **encore:** wait for the library before the story, keep focus in it, and restore a cancelled hold ([ab05503](https://github.com/KevinBonnoron/melody-manager/commit/ab05503029e4a48c341ee81ca51ddaaf20cc4c4c))
* **import:** import every entry of a YouTube playlist ([fc16138](https://github.com/KevinBonnoron/melody-manager/commit/fc16138066fd1c2eae3776744bbe201a9fda9e55)), closes [#173](https://github.com/KevinBonnoron/melody-manager/issues/173)
* **import:** look up each channel's avatar once, however many workers ask ([a493283](https://github.com/KevinBonnoron/melody-manager/commit/a49328321ffd5678d81cca581e82da1ccb36e7f9))
* **library:** keep the player bar on screen when the section tabs overflow ([bd08df1](https://github.com/KevinBonnoron/melody-manager/commit/bd08df1dd31eb128d94df7da9fdea00c92ed7f61))
* **library:** read the local tracks once per scan instead of several times per file ([8aeaf23](https://github.com/KevinBonnoron/melody-manager/commit/8aeaf233308f0106f8da2af312097766f1b6f60b)), closes [#182](https://github.com/KevinBonnoron/melody-manager/issues/182)
* **player:** keep the playhead in memory and send it to devices instead of rewriting the playback state ([0084f68](https://github.com/KevinBonnoron/melody-manager/commit/0084f688bf63d208586f0848aea5d2318c260e61)), closes [#180](https://github.com/KevinBonnoron/melody-manager/issues/180)
* **player:** make sure the playback record's subscription reaches the server ([013d2ea](https://github.com/KevinBonnoron/melody-manager/commit/013d2eaae16fb0346d126230853e5084c331571e))
* **playlists:** let only the owner change a playlist ([0602a3d](https://github.com/KevinBonnoron/melody-manager/commit/0602a3d39010150e4af0cfed31aa060b32a9f79f)), closes [#172](https://github.com/KevinBonnoron/melody-manager/issues/172)
* **playlists:** show and play tracks in the playlist's own order ([cc3f355](https://github.com/KevinBonnoron/melody-manager/commit/cc3f3554b08d40c24cae23e8494eb2fa0adbb592))
* **routes:** return 201 Created from POST /api/users ([eb42d18](https://github.com/KevinBonnoron/melody-manager/commit/eb42d1879bea42413a6d21edf85ba192d7ec73c9))
* **schema:** list every collection's fields in one documented order ([b803f91](https://github.com/KevinBonnoron/melody-manager/commit/b803f915078068f195928f43164b554f74586b91))
* **sessions:** record when a session was last refreshed ([1fcb217](https://github.com/KevinBonnoron/melody-manager/commit/1fcb217c9991edebdc4ea7d9a8f50d3743849b86))
* **setup:** take a capitalised scheme as a scheme, and stop the keyboard capitalising it ([de5a17f](https://github.com/KevinBonnoron/melody-manager/commit/de5a17fe47ffbe5c453e28570bf10e4bf4d26a7e))


### Performance Improvements

* **library:** read the whole library from the index the app already keeps ([0a7e759](https://github.com/KevinBonnoron/melody-manager/commit/0a7e759dce47bbdef0d0eef52701ef7b9412776f))
