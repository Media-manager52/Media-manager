# Versioning and image identity

This document defines the contract every Media Manager release follows. The
current release, `v0.1.0-beta.81`, was published on 2026-12-17; see
[`v0.1.0-beta.81.md`](v0.1.0-beta.81.md) and its
[GitHub release](https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.81).
Earlier releases: [`v0.1.0-beta.11`](v0.1.0-beta.11.md), [`v0.1.0-beta.10`](v0.1.0-beta.10.md), [`v0.1.0-beta.9`](v0.1.0-beta.9.md), [`v0.1.0-beta.8`](v0.1.0-beta.8.md), [`v0.1.0-beta.7`](v0.1.0-beta.7.md), [`v0.1.0-beta.6`](v0.1.0-beta.6.md), [`v0.1.0-beta.5`](v0.1.0-beta.5.md), [`v0.1.0-beta.4`](v0.1.0-beta.4.md), [`v0.1.0-beta.3`](v0.1.0-beta.3.md), [`v0.1.0-beta.2`](v0.1.0-beta.2.md) and
[`v0.1.0-beta.1`](v0.1.0-beta.1.md).

## Versions

- Product version: semantic version `0.1.0-beta.N` (pre-release).
- Git tag: `v0.1.0-beta.N`.
- Update the README's **Latest beta** link to the matching published tag with each beta release.
- `MEDIA_MANAGER_VERSION` embeds the same value in the API binary and image
  labels; `MEDIA_MANAGER_COMMIT` embeds the exact Git commit. The automated
  publish workflow labels image builds `github-<sha12>` for traceability; a
  release installation sets the product version explicitly.
- The compose project remains `media-manager`; container names remain
  `media-manager-api-1`, `media-manager-ui-1`, and `media-manager-postgres-1`.
- Database schema is forward-only. A release document must state its required
  schema and the previous compatible image digest.

## Images

Published images are immutable by commit:

```text
ghcr.io/media-manager52/media-manager-api:sha-<40-char-commit>
ghcr.io/media-manager52/media-manager-ui:sha-<40-char-commit>
```

The publish job also maintains `main` and `latest`, but release installations
must use the `sha-...` tag or a registry digest, never `main`/`latest`. The
release record must include both index digests and both platform manifest
digests.

Publishing a release also points `stable` at the release's two index digests
(`docker buildx imagetools create`). `stable` is the one moving tag meant for
installs that update themselves: the Cosmos app runs
`media-manager-api:stable`, so it only ever receives released code.

## License

The product is `AGPL-3.0-only`. Every published image contains the unmodified
[`LICENSE`](../../LICENSE) and [`THIRD_PARTY_NOTICES.md`](../../THIRD_PARTY_NOTICES.md)
under `/usr/share/doc/media-manager/`, and carries the
`org.opencontainers.image.licenses="AGPL-3.0-only"` label. The corresponding
source is <https://github.com/Media-manager52/Media-manager>. Release checks must
verify the label and both files in the published image.

Released images (`v0.1.0-beta.81`, commit `5e7058cc8de56b1eb8aff553af50e3e750436cbc`):

```text
api index         sha256:f9b2e66b2dbcc494bf83be6778c0bea5f2ecf74f9994249f407f12136f607943
api linux/amd64   sha256:57d702596d8d1a7ab44fe7a9156891028081ee34441619769a2115592f6c75cf
ui  index         sha256:b97b28e99be2ce5e9a9e542f2f46e34e7db85a73495a83723bd6c236a5a0fbc4
ui  linux/amd64   sha256:3dd9b1d85c24cb54c0debbb2e23f036d5e5d9377b0cb94e1ac8ba4ccdaa1c076
```

Released images (`v0.1.0-beta.80`, commit `97f55bc7e0daa37b985d69276a5cb5ef2b210499`):

```text
api index         sha256:a6cc778794c06505b8d09ac1ec771794410e786a07134d5b32b3cfc33d282a72
api linux/amd64   sha256:212d3cdf4b76cae2d38a42d7dc4c8319c5ac78b14112273291eb264a12b3f379
ui  index         sha256:3f20b275bcfa16acb14bd49637a32de370ffe6aa510d4882ec9ba81d464ee337
ui  linux/amd64   sha256:134cc582b2cdb414f084ca76f605f93f8b610c6dc98eb2dbaea0d787485e5c80
```

Released images (`v0.1.0-beta.79`, commit `ad07f89ff1faeb840bf27af25e5b3a15230456d1`):

```text
api index         sha256:3398f6b12a87641d5994ece3d7ca595717157e0f49fb8aa514b5641a7415edee
api linux/amd64   sha256:77add0c4138f3907364300350dacd9a24cccb4c5467dc2a70f53c22133d6a83d
ui  index         sha256:6caa65f0dcf520ffc99183674010dd22d259ceae536b3f1860f6552de34f093c
ui  linux/amd64   sha256:8068d3f112f5ff4db1202166dc44ab518f084bbcc5f985d567bd3db298ab073f
```

Released images (`v0.1.0-beta.78`, commit `30749df1459a0a53c2ad4ce5e2b89c0906d626a6`):

```text
api index         sha256:efeaa23dae5aca431bba8bd2e9395f7023f4cf51a030383ad83f8f6b3d3cadd4
api linux/amd64   sha256:f3d997e4a5726d6021e192665c1923d76cc5f98f75c832dae785b1e2958c4080
ui  index         sha256:5148900a9860721fbdaf6318cc8a8aefe42018134d72584ece1f11abf969d2b9
ui  linux/amd64   sha256:d1be930ad5293d863250cc584f926fb4b30f0e95c0fa4b94c51665ebf3e441e1
```

Released images (`v0.1.0-beta.77`, commit `5ce9d98f3defa7a22cd1dfa57317fdb3f83d5cb9`):

```text
api index         sha256:d151dc53974445bbe65cddce93adf2496514b4a9affdaa6ab92c006535a97c23
api linux/amd64   sha256:ec3d4b645fa19ad97d1d9f97ade32ec244f19507e55efa2a8fed2e91883a7964
ui  index         sha256:2c4e0def05d87bd84509442fa04664ef131ea224a33fcbc6b264a3d35dc89a6c
ui  linux/amd64   sha256:03183729fa6461537f97a06154f10b6e442b58dc5d46c66e1a82bdbe1ac0cad2
```

Released images (`v0.1.0-beta.76`, commit `1e922f020e0a1b71d63eee0bc475d40a8d9edb17`):

```text
api index         sha256:9fcb6898210f20504bdb51bc123f6c2300de19e2e18b9574c45ecb7bd401527e
api linux/amd64   sha256:ff9f2abb8600b8f1e38decb76c6e75006ae046912aeb97311976c5dd3b3ac9a4
ui  index         sha256:f5decf78791aa95eeb9e1328ce1b0f7c0232262c344e899a6ae47831c7cc1d11
ui  linux/amd64   sha256:98905f7384a1975185bbf74ef01d29aa25599f892aa73eafb67df146db2bf764
```

Released images (`v0.1.0-beta.75`, commit `8e536e9fee1e6a1d7e896ed5969c46c9617fe42f`):

```text
api index         sha256:b0bf4fc2f9220d2dbcd7113d627634466441b77cdc4d53d0bb0def28fdaa833c
api linux/amd64   sha256:93e56f441a623f9e71e4bd5092eafb2ed4e188e8051a37c072657c7bc6a3f7c4
ui  index         sha256:2ffcddeee64dedb553a372cc99b21fa445190d537347aa98f4aa26b525327ec2
ui  linux/amd64   sha256:592a1e93ac8ffdb5601c13316d6fddd485948c85fe1b96bf65d474d31e1cce00
```

Released images (`v0.1.0-beta.74`, commit `7ab6ff3de7e3010ab114f5f308b34dcb9546a03a`):

```text
api index         sha256:8d040f1bac14a6d44edd5e4228a64a68673d0dd41552e436fec3e304b444ad45
api linux/amd64   sha256:3abfc66262aa07134158c3b5b21d721f858fd3263059d2f4fc47825b5785ccc1
ui  index         sha256:a32079fe61eabc0448094c6ee5d7673e819cd6829d72689ffcc38a90718f46f4
ui  linux/amd64   sha256:24dd0b9ec129e41156f03fd100cdff88dafb45181d637f6a374197e60406be5b
```

Released images (`v0.1.0-beta.73`, commit `cf898524549bfca366f95ff811c570f93802c51f`):

```text
api index         sha256:b969168b0af2cdc3b71a2279e1fc0da0b30a8a908dc6de7d52cbaba1a00707c8
api linux/amd64   sha256:cd7f23e844b2e982e0e168f626b2e7b9ee3cf3444f7760f57242b8b3bebeb785
ui  index         sha256:88917c12be8630ed4053b76bf201bc5038fbfd2bbdff9a028e2eea894846a90e
ui  linux/amd64   sha256:eecc00aebd4507de38afdd8c4ff65a2e7c8ed5fed480bde862b047b412540b77
```

Released images (`v0.1.0-beta.72`, commit `afaba947aa8d6a8669739d71f24572b53a40f95e`):

```text
api index         sha256:3ce054ab9b59282fce13b27541d9fe12662eae3687a617b19d0653b0ab934111
api linux/amd64   sha256:46bcffc6c03d059aafac8ef48f5f2a58060b68efcd7d14821ad3d4e0cc979e72
ui  index         sha256:6a16a23818743f550581588c51834a3caba4aed469aa0b48e10cec61c2c671c5
ui  linux/amd64   sha256:83f926405a85164a5da023d71a42488adf5381d1039a0e571aa10234acc88b69
```

Released images (`v0.1.0-beta.71`, commit `116c2d66c2e5fbdb26f4ae78aebb750215fe63ea`):

```text
api index         sha256:ff980a35a38a6e6f4d6833a22ac2cd7abfdc0d54b0de4300d3ff43de876c1d32
api linux/amd64   sha256:b1163c1ea1b4d6d620c404b7ffa960418330df9d1e80e05802b048f37fa2f960
ui  index         sha256:78f8901154e0953f4af1d89fd66c7f5ed9ff3d6af8db7d632516f654b462538a
ui  linux/amd64   sha256:521ccef61da5469c9de603b00a68aad8514375dc4ebf9de4e829fc5c0daa7041
```

Released images (`v0.1.0-beta.70`, commit `94d127e50e1ae4ffad712e6b1b7c011263e27a74`):

```text
api index         sha256:6f934c1485a72279498764378a8d62c46899706bfce01949f2ed477b7da8308b
api linux/amd64   sha256:62294f7cf0a2603e693e9a5e68af2055a169c7a3d5414c8d8f5e403bc492df6c
ui  index         sha256:eb0585bb440b012cb43b315d86715d6aaf6a4f08191380c51e08db2391c6b11e
ui  linux/amd64   sha256:6c2ef49322e3998ff02ab36b0a6af8f83d80683947dff632c3ae4ef46bbe59e0
```

Released images (`v0.1.0-beta.69`, commit `9d4d3152ff10ec5a9c8253e289b4ab151b743002`):

```text
api index         sha256:e53a32b6ed6f5a2ccd8e1940280ca231eca087a98a188a0de6440d7cdacda93e
api linux/amd64   sha256:a0fa7e6df30a29e30ca7be0df8968a9fa30065eb3007eaff4b7bf07ff038ac9c
ui  index         sha256:187cde30a30d8adac934490982939068ad9bf830df6ab3d98950d0881ae66912
ui  linux/amd64   sha256:cee1edfbb1cad1dc3adc4cfd859d5de41da133d7d412c0449cc7f893ec16c931
```

Released images (`v0.1.0-beta.68`, commit `d0a469277905bee28b5be650669ea7e364cffb55`):

```text
api index         sha256:10c3b1f634ba9ef1c8eedad49799c6a9b75e749b0cb2edcadbf3a721b793ac14
api linux/amd64   sha256:54af686eaa4ab2c1710f560c4031b6f683d14e996fc91253099c3a6f1fb5f5b1
ui  index         sha256:3ddca8d3416ec13c8812bcdc5bf8a6e319aeebcfeedb1379cdc05c63c1fc417b
ui  linux/amd64   sha256:e01de184c239384ce98341c0ab5c5c1576d10446d451c7938b706284687a57cf
```

Released images (`v0.1.0-beta.67`, commit `47dfe7c38bb135f7c3f51b64d2e625fb539321ff`):

```text
api index         sha256:e4b9990d7ec0c199dc3f0d4384b04c56da4687440739c905a0acda38d172e6aa
api linux/amd64   sha256:5de669b589b4ac8dbca83bfada539b1ce69f8ca5116dc79d5ea9f0b675303a0f
ui  index         sha256:a0c2708511348b7c22e40340f2e398375659b6b41ce47c4d613e6e65bdc1d789
ui  linux/amd64   sha256:07a90ce2961045c3e692949a1b18acd1967713fb1e88c5a904be38359609303f
```

Released images (`v0.1.0-beta.66`, commit `98f3b8357b6696a6bf529baaeb8be231a1830d98`):

```text
api index         sha256:e7af4da296c70208c95b6f0338ca3b13d3717f0b7b765b9971b25196d345a905
api linux/amd64   sha256:60c2cffca05dd474e3ae447889ba70c786db109732c671e82ee775a36461afba
ui  index         sha256:f85a6cabd9450d75ed2883130fbd5b318d29995c9809618fa6df64a7921a6308
ui  linux/amd64   sha256:34eb618edf48355e83a0937f4131fd3ca825ac4628548713fa4bc7885994c66f
```

Released images (`v0.1.0-beta.65`, commit `53a16b8cbb0daee2a72c9fbc76d72541f946500d`):

```text
api index         sha256:e6882f34ec5f898e479257be45cde230b0b172f5b4606ef36d83cb2b2810ec15
api linux/amd64   sha256:535f088e3504e25c7479aaee9eb506a845e2f006d20aa6a4ea49d0494b33f9ec
ui  index         sha256:cee0aa74b50489e34f872c621367b7590f811638b8466f57c79761dc1aea07e3
ui  linux/amd64   sha256:7b6002f365826d0c731d0bd87ee841a53a05cf1570e85fa3d5f9ccd79b21dd5e
```

Released images (`v0.1.0-beta.64`, commit `05d47f84d330049fd72f76de4bcc022f0da45914`):

```text
api index         sha256:ef5138de63a7d7e8a7467f2de24b17d4005e39cafd3de655bb074f642f31018b
api linux/amd64   sha256:c116479d85d2f654500af5d49999793427bb30611b1bf2fe0e3546d8320b0f14
ui  index         sha256:e2becdd7cff139e540ee28c4eafbb227d204985a6e93c76ed046e7ecf2c1840b
ui  linux/amd64   sha256:cb3b978934b0738834452147071dc587e25e7c2225bb48bcad2a14565cd2a0c1
```

Released images (`v0.1.0-beta.63`, commit `0d1b9f03318542aa4766e06e74dab67c666828ac`):

```text
api index         sha256:4c298b36ee472bc192328e763401f5b82bc0fc0fdc1c81353a220bd30f3be657
api linux/amd64   sha256:bc053245c775f614ed02fe36bc5dc95de987074a2dc87ef282e8d32ab98c5df7
ui  index         sha256:a50b393c2ab75ffd7dac07c3b0e9ec664eb19dff4326ba65af11a156715068ca
ui  linux/amd64   sha256:a4d5a05a3d9c6fe30c3602a67770a41a967c5118890846b87943a0f3f7fa7ede
```

Released images (`v0.1.0-beta.62`, commit `cccdcda58a676f9d3507d530a0dba60243c9c809`):

```text
api index         sha256:a06448e8616af8dd7e10e5486ca5a9f834eac2cd8193662ace908eb957bbc914
api linux/amd64   sha256:a6adafeb4de66ef2368a627257986ca9c8088b488e0cf112734d0978f73645eb
ui  index         sha256:580bda869dfe601d45f422f07df460e8b6d183d3aae764629f5abe97ef8e0c3f
ui  linux/amd64   sha256:e46ed592cc7aab706d56ac05c3dc30e1f688a9261a32726af11b054085293bf1
```

Released images (`v0.1.0-beta.61`, commit `6ffe693a727135979539101a558af7a6bebccb19`):

```text
api index         sha256:9c4b3cc324b80dac9bda1c2bacc4bd95d7638719f2c0d3314e81c1312b59ad4c
api linux/amd64   sha256:7865775a6c7c9dbd23440114026e97cc6d4935ee8a057f5696f0827b2534d138
ui  index         sha256:e6aa7a2e0351f94b03954a0b397ac2cf4ae39a96ee4fc54a46d664498f1a0ec2
ui  linux/amd64   sha256:615525e7af8d47e3c1b09e4d6af784390842ca3be49461c74b57aa6f417e53ec
```

Released images (`v0.1.0-beta.60`, commit `98dfcec743ad3f84ee359a1f11dcdadaf0a30ef5`):

```text
api index         sha256:7a6fcabad0ecd9eda1d0605e414acad67da35bdba2c8f954f2b8def66aa27e46
api linux/amd64   sha256:4200dfefdcb83aeaad33d6d93dbbae6254ef7b7e35ea663e179a12b076181a6e
ui  index         sha256:9b44bda77cc8a1bcf97878a203f588f17d7c786a0abbb17fc30f0f95962d0015
ui  linux/amd64   sha256:bd6e112ee17a3542cccf249efeae9f9e1546cb9cfa5b76d1a246b829c402d518
```

Released images (`v0.1.0-beta.59`, commit `206e0436679fdbe9d2ef02f6454b7e3fdf127e20`):

```text
api index         sha256:f4d701179751f056a09b153246926c6e948b9369127c31002363e743c98fe5e6
api linux/amd64   sha256:c6fc2a44c23a375ae40de9690ef53756528bd97f852a58f72eca0fa387dd26f7
ui  index         sha256:e4873d0ea27228e4d5f07a0038108f3031c40d1219c552416d4347d1971d0ea1
ui  linux/amd64   sha256:22b30c2ca122938d0c206845b8e2c39242f743a00cb5ee436a4bc9d50559a868
```

Released images (`v0.1.0-beta.58`, commit `5079c1e7197195c6173158cf4ebc43bcb885a8ef`):

```text
api index         sha256:8b854830ddd41d2b7cacd5cc3f4b9012eff4f17c3f9291dfce3222463cfd4218
api linux/amd64   sha256:e224ae76625ba9a202435b786df8a2b5412da33703a84bc17b575922238fa0af
ui  index         sha256:50768f7d0044fd389b654501293eb7a8c8d3bbb2eef0527aa3b39527883449c3
ui  linux/amd64   sha256:b06ed9dc56c425d8e2bbe6c48e4a9d20adf4d678de0ed9a5c00eba6a4ae35d3d
```

Released images (`v0.1.0-beta.57`, commit `523b60c0c256e4e532fca2bae6cd672db2954786`):

```text
api index         sha256:ae0d670fccba4583346239e842ebcea7a5ff98ce4b1050967685710417368878
api linux/amd64   sha256:1e7f61a2d19b1a6e6399e4e5b0c33c5dcf3149cdbc9d7d7a04e700511633cfde
ui  index         sha256:73f90275db71aa443229a7bd571b3b4a45a9edee1bbf032fa0122d484a178c1d
ui  linux/amd64   sha256:d9d5f90eea198d82824a8153e81de111e81b5d7c05673090133b71a35ec4d7b0
```

Released images (`v0.1.0-beta.56`, commit `a53f80764e5d44e1425e029f8f77b139f3d1c287`):

```text
api index         sha256:4a75fca89f3365e11691c37d3074bee8d2a24ebd8fbb9ed61bf14c0f4bf73c5e
api linux/amd64   sha256:6b991811dd7b760841dd4c2330465850a41c21a299055e220c712c9fd842e52e
ui  index         sha256:5b8784a36bfbc591a2460645e5e93ab12d4b61b33f97a8f25752693055c741b3
ui  linux/amd64   sha256:4c0892815891a0359010e979a3e4c17f6a3c1c2b31479f166e8153462db2bc53
```

Released images (`v0.1.0-beta.55`, commit `ee59fa2c1f3f35530e1a835639331bfdba04038d`):

```text
api index         sha256:38fefb4779af3947933a07732b6b6ea1f5c5588ddbf64ad8e7dfc9d6b4f94735
api linux/amd64   sha256:2110260e85f1c3bfeafb923f7f9b074a8c6c84060d8101e5bfce748a70e43706
ui  index         sha256:cca7207445e9d707815d632be621742efbc710dd1f0f0033b5f2418f13c6f779
ui  linux/amd64   sha256:8eefc7a8df5c5a69a4d26a66c885030e4de65ae92104fcbede38384e57c4da1a
```

Released images (`v0.1.0-beta.54`, commit `7d2ba1f1cd98484410e0d10f37a406a16bea160e`):

```text
api index         sha256:8a9fde535fbad7bcceba4a58af152fe00a2291a0f0b37ad57bff779151d77628
api linux/amd64   sha256:41edda9256651530e6ed5084ad11002fe97b0754d14859237120c497793ae513
ui  index         sha256:dddda59c20339bc8ef5149cca9e575b20a73d63c7edbd0a34a5e33b8e74a5426
ui  linux/amd64   sha256:35547c1850033e32d4b10e2b503711a1dfb31600271a9ba96d051b14f6ab7f29
```

Released images (`v0.1.0-beta.53`, commit `da541ee303df72a146976562bc0afb10b14edb26`):

```text
api index         sha256:7d173826120408018bf6cc382770ff5dfddb56ca009802b8ea44534740c2d392
api linux/amd64   sha256:a179b3792e1b82bb337f863de2d3c6898f1d60a6b1c78410bd5148d8d591e5ef
ui  index         sha256:017d5c306a09e9b067148ab631427d4abc6a70be2345bbc22a86329f10e9fad6
ui  linux/amd64   sha256:97c8d00d8232e96cd7c6f5717ccd18af8c07bacc67b6e2ef97072cda4bd515f4
```

Released images (`v0.1.0-beta.52`, commit `c2e71845d8a0498bf22f67b29b60f1a218111c31`):

```text
api index         sha256:88b169866faa149f6c7beef386cdda36d5d0ac00ee1bc61786e7e49b5914e97b
api linux/amd64   sha256:b6f1c38704c167b703f411aff81c63b70732529a49a847dd8e8079bb8357a52e
ui  index         sha256:b6cb9766faaeeeb3860522a240dbdcbc02dd1a7981e379c1cad208867749a0e2
ui  linux/amd64   sha256:999bb98a0fac2819e108d0da9a168a1b59a1efca90c0f01d75f6d7dc9ec582d3
```

Released images (`v0.1.0-beta.51`, commit `cf622ab175680169060d82a33d7e6fe57de47eb8`):

```text
api index         sha256:44f610f61214f158067c04bafe4cad2924a9c515fe650149907da1dec327222d
api linux/amd64   sha256:a6ed1a83d3d52442d670d4ab166b12e90499dbdb2ec46825a37d7afa3860e77e
ui  index         sha256:9803e1fa3d4f2f1b30b5f9181e8505e18ba8cfc6716b86dd91bf773b354290ab
ui  linux/amd64   sha256:cf5f2a18975692a97788e08ec07cb817129f1b36df5a522c8bef5f5e9e6926f7
```

Released images (`v0.1.0-beta.50`, commit `86579bce53963a7b5c6d11aaf047f437a12b6b04`):

```text
api index         sha256:d86bbac6f7f08911151d7cb99a26c5c89a45e44a694580383bc9fe3d9337f2c8
api linux/amd64   sha256:12d1465559dcb6188e81b1daa6c78b1acf7e08268ecc8aae5ea60ec179921e4e
ui  index         sha256:9a9fa9d06e82d7280cecbe4ddc4d5de785f9abfae9bfdcfa1c2c43a7e413adad
ui  linux/amd64   sha256:06f84e824a9bb954e68d908530ff1844a4084bcc95a6c4465337f24c1d686307
```

Released images (`v0.1.0-beta.49`, commit `7cf2a6c9227924907d9e81ff2db8e472e960fb19`):

```text
api index         sha256:9c14761424e8a1feb05e481488017b5983d4d3ae5bf208ff72171d9dd697f24a
api linux/amd64   sha256:96aa758697aeb0064fc272992b00a738aa733fc2becfcf6eb7ac9a12c5314e8e
ui  index         sha256:ab7cc2c031951698855dacbdf9fcf663121297f5d848d805fa90e21c58d2a32c
ui  linux/amd64   sha256:753f0b5f79294555c15d922463a465ef9e896fae0713cac1eff2177c692c5754
```

Released images (`v0.1.0-beta.48`, commit `b0f90a73e1d27f0a3ee9f90aa51a667e556168ce`):

```text
api index         sha256:448a8eb75d4a6a244c34abd5f5f6e89a4d348c58426819ae2fa464280d0556f3
api linux/amd64   sha256:d054a15ebfe38286d696a69c57ca57dc7b517ba7eb2888002ed27c4d1fb2b17b
ui  index         sha256:29ab967165b6d3c6e7561c03ee436bea9993718ee574a86e6160b9f9302f3d90
ui  linux/amd64   sha256:d59ac0a25a2611a8eea678ead1504d5820761419c31255ccac0ec130cb559a1e
```

Released images (`v0.1.0-beta.47`, commit `e572ff3b8451947431ae4d41e840b1b3930923c7`):

```text
api index         sha256:82161ad83e9520f9df8608b0cd0d273de2b2a0307442f931cb396aa655955d99
api linux/amd64   sha256:fa7a08fb0e0636332edaa143f3092ee3ae579f8b048c1f8188b7154f7a0f4821
ui  index         sha256:d02bef86e0eec615ff9b66143aa831b636073926d0e983af845f0b61e90fe540
ui  linux/amd64   sha256:497f900fdf6d890e643066097f0590dbd572843a2bff67f427328c60dd0b7a96
```

Released images (`v0.1.0-beta.46`, commit `3648856892803dbc31644e27a6e22de14fec443c`):

```text
api index         sha256:31a922ad8885c8da57669cf43f4344e8a6dcea1e3eddcb901354be15eed69d9f
api linux/amd64   sha256:5daac03554f77cc8d9b885e1c576493fd9a9086dc776ef59ed634c0ea18143c8
ui  index         sha256:cb1ac546f6f1cd1af1495a797d81bffe53557d17d78c35defac2916f54d08dcb
ui  linux/amd64   sha256:dff90ae35aeb6a41ea250d68ad1233b774c5790ed32547f706285343787e85f0
```

Released images (`v0.1.0-beta.45`, commit `2a1f38029c5e41f7e7be4fd96a5c1eaffba36cd8`):

```text
api index         sha256:dadcede77a3a7934186c348f19a8c5d3c52cc52f713942e898211bd57c8194fc
api linux/amd64   sha256:c840f23e16349128f25602dd3a4aff21176f956add83367ffec79dbb75520806
ui  index         sha256:370af788a853fdb5053eaa33c8ea0680ee60182486782388923d43ea2e249f29
ui  linux/amd64   sha256:0dbd5963d4ae4e1bafabec5bb6636a7bbf4a66db660638d94120d2877badc953
```

Released images (`v0.1.0-beta.44`, commit `34943f121a99996c4c62e949c1b2a664c3679d7d`):

```text
api index         sha256:c496b7dc45bf5822b99d51b1c34992a87253e5771d134c527d3444410500d4f6
api linux/amd64   sha256:4f3d0522c0f9723066be363cfdee68d015c684400b95af1ba89b0127de4c63d5
ui  index         sha256:15d0b7777d627efe36535dc3431736ff2802616804c9c6e7c126cb3af8f4b0dd
ui  linux/amd64   sha256:b19c5fe330f2cff3c45275509197d2f2b07a3bacb059621d83464b0d7c15ce38
```

Released images (`v0.1.0-beta.43`, commit `0a5fb5afe6daa1151e439154df5f0b4f124a891c`):

```text
api index         sha256:ebeb6625e3a46e6966bd63d1c2f00cc22484ac23c593231b67c24ecd477d6575
api linux/amd64   sha256:321c745cdaaafe290a3106da3b61fabdaf76894f1cb27847f8019bf61e8d28b5
ui  index         sha256:4efd6038c599ecdce6bf2a88d805e6874867786d4e14b475842a587153c4d53c
ui  linux/amd64   sha256:8977201b66d7b55af2d7724b2473b165b738ecf1443643ea7c35ccd71708457b
```

Released images (`v0.1.0-beta.42`, commit `1fc98cac1231e80a36e4403f95483c99099dbf8e`):

```text
api index         sha256:6fcc7510141e4f1f04b49e5ee772841883c167238c597725e59b22f008e52843
api linux/amd64   sha256:29c145504506f737c049303f4bc2a8cd972589991e772a298314da8e1b97eeb7
ui  index         sha256:67011d1d51ec681237f4d972cc0ccb5099ce165885da0666c7358c57433fa327
ui  linux/amd64   sha256:45a83048037ae806c14299b12416315dc54cc17586973acc8bae0067459f4ec0
```

Released images (`v0.1.0-beta.41`, commit `2fc6f3e3231137c99bf8bfaeca51a77f239f4eb2`):

```text
api index         sha256:41192a7333d7bb1eeef4e49e9df19ed604f6c865e5444a96782435595ddecc00
api linux/amd64   sha256:12e13f6c2e239039853bdbeeef7a3c40cde625f376f0629bce5abd02315b9f61
ui  index         sha256:b081e4df861751d7078edaa522f83afb4f465289d0000d9e22baf4daab4483b6
ui  linux/amd64   sha256:f3f99c33546f690ba96dd1a9a5b51aa7387f9aedd9fe609d2e9d1f0d4d1ec9a4
```

Released images (`v0.1.0-beta.40`, commit `8d0ad4cea1622b2bebcd40172b7acd58762d32dd`):

```text
api index         sha256:0338ae55658d19c9f856d5715de41c5aef80138ad488ee94df852050c4cd09a7
api linux/amd64   sha256:70f043e3dab19ab9d5d87686a583c89c7ab46835f5b2a7fd522bc02638d69351
ui  index         sha256:39ae3386cab3bdb483ae99faa8d682c4172c8e83d977908667f7e4207dbbdbee
ui  linux/amd64   sha256:23286331af209feb515eda3fbef20f096d42c6b13ebb89919f00d024e7493217
```

Released images (`v0.1.0-beta.39`, commit `cd2c2eb3b3fa6e986eae4630c6fed0f1ef428096`):

```text
api index         sha256:4f5778471c1978802031f6e983f9a7949d0b7f670714be89bb71352f14ace6c8
api linux/amd64   sha256:340ea5bb95e62055286a5dd7f5ec5a28c9ce977c27a2c7eee507f101b5904118
ui  index         sha256:1d8d83e141ad05b7353ef5f0daca19ea22acc04c34438cbc42b515a4ec77c17f
ui  linux/amd64   sha256:78c11fdb12d14849b369989adc09780f1870f54ccacf46f16c67ecdb6b774a7c
```

Released images (`v0.1.0-beta.38`, commit `dad36fc6eb449a118a970348a12d1bd603547d0c`):

```text
api index         sha256:6bdcbd76b15bbb161ccbd7ed536f80702f03373885ce213c8af5a2da7f6c40c6
api linux/amd64   sha256:e86299e23ce9683a861ad386424113f9f58d962f6c95fb82a1dd308041060059
ui  index         sha256:b57e9d5bfe99daee51c3dbc8072b75f965e8a4c8feb84ec19378531b065e0ba9
ui  linux/amd64   sha256:d2253222175720b1948512ec8adf8e832f7538a1696f9193f7f2d75228c66a01
```

Released images (`v0.1.0-beta.37`, commit `fe4942ec31b45eda4c10fa46452fe1cd29ca6ea6`):

```text
api index         sha256:b2d1b7949b93bdfe1ad124e65e03202bebc20e51dcdc919bdf9f4892e2132000
api linux/amd64   sha256:3223ec19c7f3a7013d140e2948fcc3c9c6ebe714b1cb821e16abf191d90f23e5
ui  index         sha256:306033684896819699a45fde30e9d32144aa45aacfc03543e8d856321879c7f2
ui  linux/amd64   sha256:441f6b8f540709b01b44a4533ca883bbe8f4d3eee518efa540232eaae674070c
```

Released images (`v0.1.0-beta.36`, commit `ee9654240ea42bcbf8930f8ac32741edc9556276`):

```text
api index         sha256:3270016a16157e2e3e739f0f25f7525a90aa4822e4b2a68525cb88cafdcac331
api linux/amd64   sha256:0cec23b0abddeaf9ac3d4056d1f0cf35b4186600fbbb0e24c89790bb1178df48
ui  index         sha256:7ed9c9126643456b086edcf79bd3fe1646a64cb0739e7d2e6770b6421ea42121
ui  linux/amd64   sha256:9ad3cf8390dbe135609e3cc32892515893c0d8e830eac3922eb0a3c9fa71a51d
```

Released images (`v0.1.0-beta.35`, commit `b3a6180449661979d6e8d750023481bda4fc0419`):

```text
api index         sha256:495ab393248287315e13ec65d92c7bfd2b98b0087f27eebe5532e5c34bf57847
api linux/amd64   sha256:26ceef6199d7a72ba1fc7fb73acdae863d0b5d7db405bf7bbf5200ed55d9e4e0
ui  index         sha256:6fbf66d2a950dd839e705ca3337d6a4cc50abab9941656d21163f5cef16049f1
ui  linux/amd64   sha256:19363233a24f5a06b51d6959fcf951080c4185602711ff7869f9964fd05ba5a9
```

Released images (`v0.1.0-beta.34`, commit `d4a8bb5aa0b10506964790a5070e088e5d184013`):

```text
api index         sha256:5145913136a7fbefa6da4a2c0a44b963fc190e2be6051e0eee5557d7f36d7770
api linux/amd64   sha256:5b96e72e218cbe4c456c6b92a2e1235ba233515024cadaffcb835466472e5faf
ui  index         sha256:65b73819e10e59c0f6ce94e00695b733c877138dcbf29b68c444fbb1277f6bb1
ui  linux/amd64   sha256:948899c818dfe028f3f82dc715d4e0753a67f853aeb01aa3a76b8be35ae82835
```

Released images (`v0.1.0-beta.33`, commit `e9c9b3b2445699d8e58697f08aa6969c1d41275a`):

```text
api index         sha256:66aa9d848e4eb52aadeac6242cf91eea5b50606f0b685055fd6692bf99d53972
api linux/amd64   sha256:0597ae77d648e1268da8da8dedb223a1a2399a56cf25c65f4e936852ee85bddf
ui  index         sha256:f3418bb36731eda75af54b141f0d8584c4d2256a3c11ff58eb66f003a5ed3daa
ui  linux/amd64   sha256:1fe63c93ca52f6bc2bd48022f801d78f968d744e3455ad118e99b4c6ddb90fe7
```

Released images (`v0.1.0-beta.32`, commit `a664138490a61117ae53a4dd52e011fc59738114`):

```text
api index         sha256:1775f35a908e6d0b6a5b0a0add447091d33749f0f31b64122adc44b68d22d884
api linux/amd64   sha256:d3ad331aee101178056b7f4c9d08af5bd9dd70b01a2ca01c061629614fd4db9b
ui  index         sha256:0860baf4ae76ca26055b07166ea36b6650dcdba578e1a51c7b36eb00ccd81ed2
ui  linux/amd64   sha256:93d390e66f6a0f1809bcdf88c0f34f1a6272eeab487ba839d8764306ed5d7752
```

Released images (`v0.1.0-beta.31`, commit `a6a8c4e37088d0a80b0aee3139cc41a27936dd81`):

```text
api index         sha256:91a1ea3b1a0c54f8df9937ec9a8cf2a5116f9c032b936b7cd0bc0af51acf61f4
api linux/amd64   sha256:8a6b89afad23fd26f17c3a3e0171a14fe759c97ede9ac3d2862a8d58e58fc4c2
ui  index         sha256:b35761d7b9747aa88206ab52c604b3345703d2e2d0130a2707d4d3e57784376c
ui  linux/amd64   sha256:e453c4f2f86f35370d2043a7079003b1ef9177295cd4c9b7533c75b2c752c15c
```

Released images (`v0.1.0-beta.30`, commit `73b55dee474ff30afcc8d144e5356836de04c8ed`):

```text
api index         sha256:dd96d6b411b2b26895a08ac63714841dee3870bbca3c9c48e24dbefa94f2e59a
api linux/amd64   sha256:a12823d53d0b4a3c257c8d37594177174d0614875378f474e6a1e2ff538ebeff
ui  index         sha256:9735027a05072e3d4ac325ad7f98d8f41c82830fceec6ed3b2b04281f194adcf
ui  linux/amd64   sha256:8dc0b178e5d6c1703135b9c38c29463b7499ece42a7ceeb83606cc2a95a47465
```

Released images (`v0.1.0-beta.29`, commit `89af0bfdc24c9be28d5b1aef281b9a754ce56d19`):

```text
api index         sha256:3001e251045cb801ccc10a59b9eca0219b5dac3fbbfb6f85738e1c42a86efd26
api linux/amd64   sha256:dbc1e9e41edc6095ac3f32a439143cbeec662b169b12daa357a92d817c13a02f
ui  index         sha256:4530c7ece654a22242753944318ba9d00092418d249284ef3be1665a8feded05
ui  linux/amd64   sha256:af400ff58d0024758a7ddfde3d9f3fda6e2fc8a4d71538e02f3834202f7dd443
```

Released images (`v0.1.0-beta.28`, commit `f219944588c8e3ab717ea172cca19a529bc8bc91`):

```text
api index         sha256:cd5081d2f72a235832e15fc0799be010baf1fc276b7b7fdb3dae79c44cd7c0fe
api linux/amd64   sha256:3911a678465d43e559be74f5b80d52f3844a2ebfc596658cfa9ae9a977bb9f10
ui  index         sha256:b565f33ffbd6d3587f32e0416786d6c71f9385811a20f80c9a25e887c3f52729
ui  linux/amd64   sha256:61d8d6f55145993efb578ddb99bf0d80ca3e30bff57e1fe3f3559d0d480a6831
```

Released images (`v0.1.0-beta.27`, commit `af5f7e5d53fd61d5895d05bc8bfe33a6b8772d90`):

```text
api index         sha256:8b9d0ff0a221461d2476a6db6edfffb97eaea2049f70feb0f24a50f8b52108ef
api linux/amd64   sha256:a517191e5e484fcea451c0914e93aea655a7f9ac173b10ad3278c8386198ee05
ui  index         sha256:9ab1df284d8cd087b1f918c61a00e081fb970b2a67ccc45321bb34ebdb8f99a7
ui  linux/amd64   sha256:5fa12ed24f5f70eb52a070e5999b9c4375f05a7305b83b7eb467f3e5e7d11c80
```

Released images (`v0.1.0-beta.26`, commit `34397c48364f5387b761411ff90d9e796c19fb0f`):

```text
api index         sha256:ed27ee976298253bd7891cb25be1ff474ea39d2dd1ccb18bc7027e0a5883cd74
api linux/amd64   sha256:c1dbbdecbae2d0cd82a6be2f1be2ed9ec09424fca2fe29f419ed6a39aa5f273c
ui  index         sha256:6a39e34402fc5628638485925ebb32f3223de4847caa85f10de7c1bb8a04ad8c
ui  linux/amd64   sha256:a106ad934a679f106019fd1db149d3af12aab0ec7e6d79283b6c0488fe5abe3c
```

Released images (`v0.1.0-beta.25`, commit `ff490484a89a16b2e111e30b6e38d2ea4e3f301e`):

```text
api index         sha256:07168c56859f334de31f619af9784b8a731e99dd23ef03c91a0128d27c45a3f9
api linux/amd64   sha256:75b73e1d4127fe9c5de64355d283e83f1e1e184d1f8189b2159ef90958342cb7
ui  index         sha256:095be5659df7501b1affbfb071f5895698b9d3cc64fcf1de58aec189753e2a28
ui  linux/amd64   sha256:3f5b5b60b0d1f9acd0a487ff2c7b4935e424d923dd04373d860a3eb6fea7b9df
```

Released images (`v0.1.0-beta.24`, commit `f7e31942473ba8ddabd1fc61cb5a96ddbff28584`):

```text
api index         sha256:c190be72df782445f46ed3826320ba828fb6888a59496aa5fd3c36df09184b75
api linux/amd64   sha256:9eb4795b05c0c75e01a90df3b77e6509d4f698a536b2285c27c2ca6b4a36cf7f
ui  index         sha256:3f485011fd393721a10e25016cc297de332123d43c4f4f10dddbf215a68825c7
ui  linux/amd64   sha256:067a6124796cd4181f61a6f08ad836b4d64a8be070dde38e57ab9f032d3a912a
```

Released images (`v0.1.0-beta.23`, commit `adb784457bfc77def080ec8b21a5cc9e135159fe`):

```text
api index         sha256:3d1a0c945a4de4ca47421ac77bd773f4311a44cb4b92f2f28e61ca0ea086e9ef
api linux/amd64   sha256:bca94887523ae82eaafe4a958e4b430331233928d599c885d39bafd27ecee0ea
ui  index         sha256:36adbea8a1acfad14a95af5f719a7bbc8b0f2c3f91d83293a6943d54de7dc103
ui  linux/amd64   sha256:3466f4921a04f4285bbaadf1bd4accf6b18cdad259c2de57a38696b93228d9aa
```

Released images (`v0.1.0-beta.22`, commit `d4d56bd60534ab4556a3d051f0042e0fa27ae982`):

```text
api index         sha256:1bc1c341512d7e91da876a87f1f8eff67d29d923f37de27520d8cf2209388617
api linux/amd64   sha256:4dae97412c262f47b1e423ed6c25a4088a900fce6f8ab9d752229fce2cc6b909
ui  index         sha256:1553a8373ae781852ad16b18ef3fc27f6bd60ab14956459467fe579af0cfaf6b
ui  linux/amd64   sha256:4cffd68a491cc710b070e4a7a0812f676d121f096269be9a5a6a23edd6dbad69
```

Released images (`v0.1.0-beta.21`, commit `54197c6ccc63903c90ad40e47310b458d0181df9`):

```text
api index         sha256:10701759b92b59eebea9becb232b8e3b3c8393e4a5bd1cf237427b619ebbafa9
api linux/amd64   sha256:4e269a8eda1f73723b76d59df9cf2afb8fd54b8b353cdaace5b1984227bd7e74
ui  index         sha256:e3333a1978c6e949742a37e447f068d7718f2d1105d174781d4b458aec6ff17f
ui  linux/amd64   sha256:abc0cbe02f5c622908949541d103212b8611da9cceaa1fb7314cf0d3533cad6d
```

Released images (`v0.1.0-beta.20`, commit `814f5c8d88f1bed664c41840d3e7d0b1a031dafc`):

```text
api index         sha256:3bf1daec0f5836405986cd0c30171f6432dd1b787ffbd01d6a43ada38adc4804
api linux/amd64   sha256:716e3ce933d7b5ab7df2c03a7dc28f74d7d5b98ab91e1fecb13f0982af46fcf1
ui  index         sha256:0afbd27698924f38d75aa746adccc544d200551846530e74b88da2e8b9741609
ui  linux/amd64   sha256:19d2625c02c4124bd626cf5c604b06d5f2e338c92dbeaf5a640fd09fa194059d
```

Released images (`v0.1.0-beta.19`, commit `bc812957fd8e236303145341670e6a909c39cb84`):

```text
api index         sha256:f36d65708a9c7fb9ada6dd272711800ffd80f8ce60172176ec9610911d1bd957
api linux/amd64   sha256:7dea56abaeff183ae255530c2a23b335f5432b56a32e6c704e7362683ba47762
ui  index         sha256:9f55b999a64cfada2f1d76a37e837243a3baa50c3693f74185af42883ccede37
ui  linux/amd64   sha256:3239a07f5022774b4ba4a03ea78b317e44b008b04bfe6f6b4d4c819ce2baf11c
```

Released images (`v0.1.0-beta.18`, commit `a361ef97560058dfe29e519ca5f32cfaa7f96efd`):

```text
api index         sha256:1106ad263d4ad60123388910bcd259d6e426432ba9c615f21fb358b163d96ccc
api linux/amd64   sha256:56221b0d52d2008588767474ff1cb2a98aea6223b100ba7130b5cafaa05176f9
ui  index         sha256:3c44b96cb11c5ca049aa3cdcd0b4d5b5ad18eb4cdfd638ed1edeff3451a8a725
ui  linux/amd64   sha256:96d25013cff8ba1eda0ebcda6187a11caaea126aaf800b1c669be1b4df82d703
```

Released images (`v0.1.0-beta.17`, commit `d89572098d0e1d1b1e42fa0ec4c8422922ad5853`):

```text
api index         sha256:baa41de363b6db62c9e0491e23e8b6b81e3b5e274858764f60b2b240d5afdf99
api linux/amd64   sha256:822b8c82da2a9d04ca88a40ba8e7f5d124297a7cb31db6d6627b8fa1ec7931e7
ui  index         sha256:470374296eeb239614966b83f206af0e5d709ba4262f1634d93cb53a90dd1fbe
ui  linux/amd64   sha256:217f5fa7e398af5a13e730a6fde6148f41a3341ab10b1dd99b4f56a97ddc73b3
```

Released images (`v0.1.0-beta.16`, commit `59c568653f00d7f61c73a9bb8083fa348bd3f534`):

```text
api index         sha256:3dba1e502236868fe570be75c16205be501e660b98050b585e34197c1f3fecae
api linux/amd64   sha256:1af4a1053a5e0111fac9a54a3e0f8a452a329fbaeec2eb044cf8051851c2bb58
ui  index         sha256:72dd6623cddf38f9c68984805f42188d4b91efbc7a48bb112715c6209567186a
ui  linux/amd64   sha256:02d23ea0047256547c7c1eaa83e8422fddbc1f912d81bd94774e92ea3425f5fa
```

Released images (`v0.1.0-beta.15`, commit `f97c60a445025a5d8e9e66b812ff951d29f5912d`):

```text
api index         sha256:bb730cbfff87b15045564b7aba646e97b8407c17a3e9f4998c2c92e1c59604f6
api linux/amd64   sha256:60beb9915e6a6a461d5ce54903b0dbb8bd2f3fb9b1650dd67896ffb46320ffed
ui  index         sha256:f35f1ce7aa6d97c9635774653b0479ed79650a2d8307e8e27a89242c34f08aef
ui  linux/amd64   sha256:5df15be8b1e150957ff26653e89f500aa501dcc797aebbc0c9292de5c8313cef
```

Released images (`v0.1.0-beta.14`, commit `7d1ad1b2d3622509e49fea2df8481553611ddba6`):

```text
api index         sha256:1ea1778f0850536be1a711b5d2eb728bda5b364f0a2b8b495e0b4fbc6fd4402d
api linux/amd64   sha256:785f8c5b6123691840b41c7d373c67a0273d58042e31ff12f742decde81fbca4
ui  index         sha256:67c8ce1869c259a620befc8cfb063c50e0e2a65ad8e970d44391956ab678a537
ui  linux/amd64   sha256:ea087eb5e6404ac7206e4814a0d90f2555b09326b8b551258f7f13718740fdd3
```

Released images (`v0.1.0-beta.13`, commit `7d32aa68895b4264ba2280a57d6ac55d1105b8cc`):

```text
api index         sha256:8fffd2eff84d816f2c90b2fe43a87d29be40dcd832ee7b0908898874e31d7c2a
api linux/amd64   sha256:eb7ec9f2d155f3cec7d766bb2aac69f379379f1416161f5cef8f7dd80f0ce329
ui  index         sha256:1f58b59e41f6a9b8e065f3b2174be26cc5d919cedc2cf9faf87114a99545af8d
ui  linux/amd64   sha256:5417bf474e27a2fab84a2a13547666f24025c5479b30205f7b75a13db042de37
```

Released images (`v0.1.0-beta.12`, commit `9aa1ea72f687a007373ec8a87eb4a3fad40f26e8`):

```text
api index         sha256:f5ce93b7ec2d609b5ddeb4ce49fc3a237a6a45748735598df3ec2d7e9e9e3d97
api linux/amd64   sha256:46fd463bfd7f27b829e75624632ffd5d8a2bc2bd136e9d1d1f9c722848b630ba
ui  index         sha256:d7a7b2749f6b6ffad4f560ef17efe2d0fb343ddd12ae8cfcee7bf775d38e09ba
ui  linux/amd64   sha256:38279d257b1ef6a9109c5f1c056f02cbc48aa0a630c21967534f9e23c0a8c389
```

Released images (`v0.1.0-beta.11`, commit `b7a0c69b1886459c7c31c59c573bd48ebbb524a0`):

```text
api index         sha256:9d160b24d52a1be786dc6a910295423ef66a556f55eebc05d518e79e9fc483e5
api linux/amd64   sha256:f6ff7014039d69c6e83854207bdab91917b90d8a182573c65ded163d35a5d03f
ui  index         sha256:d632cc55a2a40b6dbd2135b53672c2c7fc75427bdbfdff4c1442b2985f67288a
ui  linux/amd64   sha256:638be9be2e81e6c62557751472337851bd5de13e66cbe2fe2086798d70431b77
```

Released images (`v0.1.0-beta.10`, commit `03e1c1a4cfe59937a48312354c4eb3587a094b11`):

```text
api index         sha256:65e7baa952ceefbb9195526302cbba6e4b92aacb083e2b1fc7dc83c15f3fdeb0
api linux/amd64   sha256:945a0954a5d930dd2943b4a51c2450c60f68f561683917f4db408da014e6cae2
ui  index         sha256:cafe4da286a9cfa3345a55a79bacbc9cf8b9e7641c9410cfeaaaa647b1f12c2b
ui  linux/amd64   sha256:16c99dace804ebccec2fc506b3f740bf032b7cc0a9ed8a0fd746cb8a00ab6311
```

Released images (`v0.1.0-beta.9`, commit `9160aae85642ccdbfc7aaad90722b0539bd7289d`):

```text
api index         sha256:9673a1856fe4f937db30e86e7b5c80afa3fcf73ea1ae32e0fdad790480691f91
api linux/amd64   sha256:d04474940f90eb4ecc20b7b23a72ac6192063eb8d3071a69394de30cb9c024f3
ui  index         sha256:ebf32c62d956f52af994cd24b26c4849ba324f730b720e4ff73fae02f0c04854
ui  linux/amd64   sha256:72abc0209ac5bf5263fda2d2278e6dedb4646d81bcff23e4e909726835d10e39
```

Released images (`v0.1.0-beta.8`, commit `94010c112bf288a6532341cb36c36a23aa5fc4e4`):

```text
api index         sha256:8f635c43bc77adfa2f72a7f83026317111060dbbbc8d586830c64c5aeb10f466
api linux/amd64   sha256:1b616b1781c9319d3014af64ccf9ac1d0a12634d7e7eca96eed768c2b1e097b2
ui  index         sha256:b70000dd80b28f9dcac464eec3dfc4d1acad902e0c091249f93951e34b750410
ui  linux/amd64   sha256:97a19edb8a844ece0dc29d56909f9ec8c8eb790b343f8979783a776f329d5e26
```

Released images (`v0.1.0-beta.5`, commit `db81e67986b15a4886db4ea8f6e027422bd1f439`):

```text
api index         sha256:452276a24987b1bdea8bfefe35c68797260807c2b016efa5d2834416228b7070
api linux/amd64   sha256:ee4f8f624cf059ef7b3155a472b95fd094fba26c9edb9b57f00e6a7f99cc8af7
ui  index         sha256:3378a32013163276122955fbe7ed6759d32fd735161fdea5934bd66d3a3ae9e8
ui  linux/amd64   sha256:3364fa8a56381407aad8e431e4e461268c7f5411aee0897f82aa90a8af2f8a7d
```

Released images (`v0.1.0-beta.4`, commit `f928173a21e9045016783f56820e1a6fd06fbc81`):

```text
api index         sha256:08e74b5096d62e1fe37f8bc373a85315886b61f351fa1263b25de02565ac7043
api linux/amd64   sha256:1c2c5ab8a23bf5893bd3776653e2901d914636b700418fd831f24cc7033a0c00
ui  index         sha256:d2bf1b855f2aad923e8859849b198ebe9a582e19dbba94c8fadf43dca2c38163
ui  linux/amd64   sha256:6841a0230556090e6a397b805a158e94c7ba160e8636af6ca32ea25ec55f59b0
```

Released images (`v0.1.0-beta.3`, commit `c11b8997c7cf40bc5fdb4518fb1dc75a542b80a7`):

```text
api index         sha256:15cc6381bcf68a0244ed40acb34d709266521b5987e2da0980ffb2407b685f94
api linux/amd64   sha256:19935042fb3022dd26240b0e736d072cce6810019c6cf3416db64699288cc8a4
ui  index         sha256:0075d0d9bc5f06909b8b907025eeb2d187a0d27db20c975e830e467cdd1a64f8
ui  linux/amd64   sha256:441c01a5c14147921895724ce7f25a135e82355505335d1ded9c906653f09569
```

Released images (`v0.1.0-beta.2`, commit `bb24c654a6c881a896f863bf24a88962312d5aec`):

```text
api index         sha256:ed9e3685149bbc15cdf26907bacac1bbb81ae04a07df47a326ce24e69c515d49
api linux/amd64   sha256:5b87d38ae546e88168f33fdff2ebf351c59ec6afa4232433cd4392595efe8cb3
ui  index         sha256:ef131754a741a80edc311d823495b6830d273062c975cf6489811f9d80f7136d
ui  linux/amd64   sha256:35ed881fdbe227098916ce10a21b857acc28878129df2d2bd8e93424d7a4cd1a
```

Released images (`v0.1.0-beta.1`, commit `0041902eb32e1a5d3aa1d983fe61329e7c5c487c`):

```text
api index         sha256:971d073a1d5083745ffd495ea12acda2c4293d16e584f6dd5769cc5e743535a5
api linux/amd64   sha256:9b60c4e2870e9c857ee86463b5e1a2931f36c0653a12ad964fc3c673cc582a94
ui  index         sha256:6051f4ff129dc276f3530360446a1d79270b4ff33c9f4a768a2300274efe78d2
ui  linux/amd64   sha256:41ddf532a57df8c25efbc76d8786408851d890dcd0f20645c8d57fe289c62837
```

The earlier unreleased baseline (main merge `c82d44ab08afe24b34d3f8c4105d61d22e45a5ec`)
used api index `sha256:941690e3980a2b3809585fee396c793aeffcb41d7171942f8083283465e6bf4b`
and ui index `sha256:f9c6fe02f4a287c05b79b38727ad27568768bd61e02430d48df5e209b9f1eb22`.

## Supported platform for beta

- Linux `amd64` only.
- Docker Engine with Compose v2.24 or later (`include` and `!reset` are used by
  `compose.release.yaml`).
- PostgreSQL 18.6 Alpine is the tested database image.
- ARM64 is explicitly out of scope for v0.1.0 Beta.

## Upgrade and rollback

1. Record the current image digests and schema.
2. Create and verify an encrypted backup; retain its encryption key separately.
3. Pull the next immutable image pair and recreate only API/UI, or use the
   verified deployment broker for production.
4. Migrations run transactionally at API startup. Wait for `/health/ready` with
   the expected schema.
5. Rollback to the previous image requires restoring the pre-upgrade database
   backup into a fresh database; schema-49 images must not run against a schema-50
   database.
