package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/puyokura/primeopinion-cli/internal/device"
)

func cmdDevice(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: primeopinion device shot|tap|swipe")
		return 2
	}
	adb, err := device.ADBCommand()
	if err != nil {
		return fail(stderr, 1, err)
	}
	switch args[0] {
	case "shot":
		fs := flag.NewFlagSet("device shot", flag.ContinueOnError)
		fs.SetOutput(stderr)
		out := fs.String("out", "", "output PNG path (empty prints base64 length only)")
		fs.Parse(args[1:])
		img, err := device.Screenshot(adb)
		if err != nil {
			return fail(stderr, 1, err)
		}
		if *out == "" {
			fmt.Fprintf(stdout, "captured %d bytes (png)\n", len(img))
			return 0
		}
		if err := os.WriteFile(*out, img, 0o600); err != nil {
			return fail(stderr, 1, err)
		}
		fmt.Fprintf(stdout, "wrote %s (%d bytes)\n", *out, len(img))
		return 0
	case "tap":
		if len(args) != 3 {
			fmt.Fprintln(stderr, "usage: primeopinion device tap X Y")
			return 2
		}
		x, err1 := strconv.Atoi(args[1])
		y, err2 := strconv.Atoi(args[2])
		if err1 != nil || err2 != nil {
			fmt.Fprintln(stderr, "x and y must be integers")
			return 2
		}
		if err := device.Tap(adb, x, y); err != nil {
			return fail(stderr, 1, err)
		}
		fmt.Fprintf(stdout, "tapped %d,%d\n", x, y)
		return 0
	case "swipe":
		flags, pos := splitArgs(args[1:], map[string]bool{"--duration": true, "-duration": true})
		fs := flag.NewFlagSet("device swipe", flag.ContinueOnError)
		fs.SetOutput(stderr)
		dur := fs.Int("duration", 300, "swipe duration in ms")
		fs.Parse(flags)
		if len(pos) != 4 {
			fmt.Fprintln(stderr, "usage: primeopinion device swipe X1 Y1 X2 Y2 [--duration ms]")
			return 2
		}
		var n [4]int
		for i := 0; i < 4; i++ {
			v, err := strconv.Atoi(pos[i])
			if err != nil {
				fmt.Fprintln(stderr, "coordinates must be integers")
				return 2
			}
			n[i] = v
		}
		if err := device.Swipe(adb, n[0], n[1], n[2], n[3], *dur); err != nil {
			return fail(stderr, 1, err)
		}
		fmt.Fprintf(stdout, "swiped %d,%d to %d,%d\n", n[0], n[1], n[2], n[3])
		return 0
	default:
		fmt.Fprintf(stderr, "unknown device command %q\n", args[0])
		return 2
	}

}
