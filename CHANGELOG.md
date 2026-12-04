# Changelog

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
