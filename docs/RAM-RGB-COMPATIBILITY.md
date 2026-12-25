# Kingston FURY Renegade DDR5 RGB compatibility

## What is confirmed

GIGABYTE's RGB Fusion 2.0 partner list explicitly includes Kingston FURY Renegade DDR5 RGB. The list describes support for Z390 AORUS and later motherboards.

Kingston says it has verified FURY Renegade RGB memory with the RGB control software provided by GIGABYTE, ASUS, MSI, and ASRock. Available effects may vary by motherboard.

GIGABYTE lists the B850 AORUS ELITE WIFI7 ICE among its RGB Fusion-capable boards and documents three addressable 5V RGB headers on this board.

References:
- [GIGABYTE RGB Fusion 2.0 memory compatibility list](https://www.gigabyte.com/microsite/512/partners.html)
- [Kingston FURY memory support and RGB compatibility FAQ](https://www.kingston.com/en/support/technical/products/gaming-memory)
- [GIGABYTE B850 AORUS ELITE WIFI7 ICE](https://www.gigabyte.com/Motherboard/B850-AORUS-ELITE-WIFI7-ICE-rev-1x)
- [GIGABYTE Control Center supported products](https://www.gigabyte.com/Consumer/Software/GIGABYTE-Control-Center/global/index.html)
- [GIGABYTE RGB Fusion SDK](https://www.gigabyte.com/mb/rgb/sdk)

## What this app supports today

- The app can send wallpaper colors to selected motherboard 5V ARGB headers through the verified IT5711 controller path.
- AIO fan LEDs can follow that output only when their ARGB lead is physically connected to one of those motherboard headers.
- The AIO LCD uses its separate USB transport.
- Kingston RAM is currently **not controlled by this app**.

## Why RAM output is still disabled

GIGABYTE's RGB Fusion compatibility list establishes compatibility with GIGABYTE's supported RGB software. It does not, by itself, establish a callable RAM-module API for a separate application. GIGABYTE describes its public RGB Fusion SDK as a way for third-party software to control motherboard digital lighting, but we have not verified a documented RAM-control interface for this exact B850 + Kingston setup.

The repository contains an optional OpenRGB SDK client, but it is not connected to the app's engine or UI. It requires a separately running local OpenRGB server and currently lacks the save/restore behavior needed to guarantee return to the RAM's previous lighting mode. It is therefore not enabled as a live RAM backend.

## Safety rule

Do not send raw SPD/SMBus writes to the DIMMs. A RAM backend must first identify the exact memory devices and zones, use a documented or independently verified control interface, preserve and restore the previous lighting state on disable/shutdown/failure, and remain isolated from the LCD USB sender.

Until those conditions are met, the app leaves RAM lighting alone. This is an app integration limitation, not a claim that the memory is incompatible with the motherboard.
