# WreckTriggers

Adaptive triggers for the first Wreckfest on PC with a PS5 (DualSense) controller.

## Use it

1. Plug the controller in by USB and run `WreckTriggers.exe`.
2. Type `t` and press Enter. The four-step test checks the triggers without the game.
3. Start Wreckfest and a race, then drive. The window says "Effects on!" once it finds your car.

To stop, close the window. The triggers go back to normal.

## What you feel

| Trigger | Effect |
| --- | --- |
| Brake (L2) | Gets stiffer the faster you go, and judders under hard braking |
| Throttle (R2) | Light spring, buzzes when sliding or launching, goes slack in the air |
| Both | Shake on crashes and landings |

Launch buzz and brake judder are estimates from speed and pedal position. The game does not share engine revs or wheel lock-up.

## Settings

Edit `WreckTriggers.ini` in Notepad. Saved changes apply within a second, even mid-race.

Online, your car is not always slot 0. Type your place in the lobby list (counting from 0) and press Enter. The km/h reading should match your car.

## If something is wrong

- **Test does nothing:** close DSX or DS4Windows, then try again.
- **Test works, but not in the game:** in Steam, right-click Wreckfest > Properties > Controller and try changing Steam Input.
- **It never says "Effects on!":** a game update may have moved the car data. `WreckTriggers.log` shows what it found.

## Safety

It only reads Wreckfest's memory and never changes the game. Anti-cheat software can still dislike programs that read other programs, so close it before playing Valorant or anything on FACEIT.

## Build

Needs Go 1.21 or newer and nothing else:

    go test ./...
    GOOS=windows GOARCH=amd64 go build -trimpath -o WreckTriggers.exe .

## Credits

The location of the car data comes from [SpaceMonkey](https://github.com/PHARTGAMES/SpaceMonkey). Trigger effect formats were documented by [Nielk1](https://gist.github.com/Nielk1/6d54cc2c00d2201ccb8c2720ad7538db), and the controller message layout by [pydualsense](https://github.com/flok/pydualsense).
