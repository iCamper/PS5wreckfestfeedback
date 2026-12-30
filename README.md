# WreckTriggers

**Adaptive triggers for Wreckfest on PC, using a PS5 controller.**

Feel the brake get heavier with speed, the throttle buzz when you slide, and both triggers shake when you crash. It works with the first Wreckfest (2018), not Wreckfest 2.

![The WreckTriggers window, with live trigger views and strength sliders](docs/window.png)

## What you need

- Windows 10 or 11
- Wreckfest on Steam
- A PS5 controller (DualSense or DualSense Edge), by USB cable or Bluetooth

## Getting started

1. Download **WreckTriggers.exe** from the [latest release](https://github.com/iCamper/PS5wreckfestfeedback/releases/latest) and put it in its own folder. There is nothing to install.
2. Connect your controller.
3. Open **WreckTriggers.exe**. Windows may warn you that it doesn't recognise the program, because it isn't signed. If you're happy to go ahead, choose **More info**, then **Run anyway**.
4. Press a **Try** button in the window and squeeze the triggers to check they work.
5. Start Wreckfest, get into a race and drive. The window says **Effects on** once it finds your car, usually within about 10 seconds.

Leave the window open while you play. Closing it turns the effects off.

## What you'll feel

| When you... | Trigger | Feeling |
| --- | --- | --- |
| Brake | Left (L2) | Pushes back, harder the faster you go |
| Brake very hard | Left (L2) | Pulses |
| Slide sideways | Right (R2) | Buzzes, stronger the further you slide |
| Floor it from a standstill | Right (R2) | Buzzes |
| Leave the ground | Right (R2) | Goes loose |
| Crash or land | Both | Shake, stronger for bigger crashes |

Normal controller rumble still comes from the game.

## Settings

Everything is in the window, and changes apply straight away, even mid-race.

- **Overall intensity** turns every effect up or down together. Start here.
- **Effects** sets each one separately. 0% is off, 100% is the recommended feel and 200% is the maximum.
- **Try** plays an effect without needing the game.
- **Sensitivity** sets how small a slide or bump sets off an effect.
- **Reset to defaults** puts everything back.

## Playing online

WreckTriggers needs to know which car is yours. In single player that is always car number 0, so leave it alone.

In a lobby, count your place in the player list, **starting from 0 for the top name**, and enter it under **Your car number**. Do this as soon as you join, because the list can change later. If the speed shown in the window matches your car, it's right.

## Bluetooth

Pair the controller in Windows as usual: hold the **Create** and **PS** buttons until the light flashes, then add it in Windows Bluetooth settings. WreckTriggers detects it by itself.

If the game stops responding to the controller over Bluetooth, turn on Steam Input for Wreckfest (see below).

> Bluetooth support is new and has had less testing than USB. If it doesn't work for you, please open an issue and attach `WreckTriggers.log`.

## Fixing problems

**The Try buttons are greyed out.**
The controller isn't connected. Unplug it and plug it back in, using a cable that carries data and not only power.

**Try does nothing.**
Close other controller programs such as DSX or DS4Windows, then try again.

**Try works, but nothing happens in the game.**
In Steam, right-click Wreckfest, choose **Properties**, then **Controller**, and switch Steam Input on or off.

**It stays on "Wreckfest found".**
Make sure you're in a race and moving. If you're online, check your car number. If it never connects, a game update may have moved the information it reads, so please open an issue.

**It says Windows refused access.**
Wreckfest is probably running as administrator. Close WreckTriggers, right-click it and choose **Run as administrator**.

**My settings don't save.**
Move WreckTriggers to a normal folder, such as one in Documents.

When you open an issue, attach `WreckTriggers.log`. It's in the same folder as the program.

## Is it safe?

- It only **reads** from Wreckfest. It never changes the game or its files.
- It never connects to the internet. The settings window is a local page that only your own computer can open.
- **Close it before playing games with strict anti-cheat**, such as Valorant or anything on FACEIT. They can object to programs that read another game's memory, even though this one only looks at Wreckfest.

## How it works

Wreckfest doesn't share driving data with other programs. WreckTriggers finds your car's position in the game's memory and works out speed, slides, jumps and crashes from how it moves. It combines that with how far you're pressing the triggers and sends the effects straight to the controller.

The game's engine revs and wheel lock-up can't be seen this way, so the launch buzz and brake pulse are good estimates.

## For developers

You need [Go](https://go.dev/dl/) 1.21 or newer. There are no other dependencies.

```
go test .
go build -trimpath -ldflags "-H windowsgui" -o WreckTriggers.exe .
```

On Mac or Linux, put `GOOS=windows GOARCH=amd64` before `go build`.

| File | What it does |
| --- | --- |
| `main_windows.go` | Ties everything together |
| `win_windows.go` | Talks to Windows, the controller and the game |
| `finder.go`, `scan.go` | Find your car in memory |
| `physics.go` | Turns positions into speed, slides and hits |
| `effects.go` | Decides what the triggers do. Start here to change the feel |
| `report.go` | Builds the messages sent to the controller |
| `config.go` | Settings and their defaults |
| `server.go`, `ui.html` | The settings window |

## Credits

- [SpaceMonkey](https://github.com/PHARTGAMES/SpaceMonkey), for where Wreckfest keeps car positions
- [Nielk1](https://gist.github.com/Nielk1/6d54cc2c00d2201ccb8c2720ad7538db), for documenting the trigger effects
- [pydualsense](https://github.com/flok/pydualsense), for the controller message layout

WreckTriggers is a fan project. It is not connected to Bugbear, THQ Nordic or Sony.

## License

[MIT](LICENSE). Free to use, change and share.
