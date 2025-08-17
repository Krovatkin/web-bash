package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"syscall"
	"unsafe"

	"github.com/creack/pty"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/websocket/v2"
)

func main() {
	app := fiber.New()

	// Serve index.html directly from current folder
	app.Get("/", func(c *fiber.Ctx) error {
		return c.SendFile("./index.html")
	})

	// WebSocket upgrade middleware
	app.Use("/ws", func(c *fiber.Ctx) error {
		if websocket.IsWebSocketUpgrade(c) {
			c.Locals("allowed", true)
			return c.Next()
		}
		return fiber.ErrUpgradeRequired
	})

	// WebSocket handler
	app.Get("/ws", websocket.New(func(c *websocket.Conn) {
		handleWebSocket(c)
	}))

	log.Fatal(app.Listen(":3000"))
}

func handleWebSocket(c *websocket.Conn) {
	// Start bash process with PTY
	cmd := exec.Command("/bin/bash")
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")

	ptmx, err := pty.Start(cmd)
	if err != nil {
		log.Printf("Failed to start pty: %v", err)
		return
	}
	defer ptmx.Close()

	// Set initial terminal size
	setTerminalSize(ptmx, 80, 24)

	// Copy PTY output to WebSocket as binary
	go func() {
		buf := make([]byte, 1024)
		for {
			n, err := ptmx.Read(buf)
			if err != nil {
				if err != io.EOF {
					log.Printf("PTY read error: %v", err)
				}
				return
			}
			
			// Send as binary message
			if err := c.WriteMessage(websocket.BinaryMessage, buf[:n]); err != nil {
				log.Printf("WebSocket write error: %v", err)
				return
			}
		}
	}()

	// Copy WebSocket input to PTY
	for {
		messageType, message, err := c.ReadMessage()
		if err != nil {
			log.Printf("WebSocket read error: %v", err)
			break
		}

		// Handle both binary and text messages
		if messageType == websocket.BinaryMessage || messageType == websocket.TextMessage {
			// Check if it's a resize message (text)
			if messageType == websocket.TextMessage && len(message) > 7 && string(message[:7]) == "resize:" {
				// Parse resize message: "resize:cols,rows"
				var cols, rows int
				if n, _ := fmt.Sscanf(string(message), "resize:%d,%d", &cols, &rows); n == 2 {
					setTerminalSize(ptmx, cols, rows)
				}
				continue
			}

			// Send input to PTY (raw bytes)
			if _, err := ptmx.Write(message); err != nil {
				log.Printf("PTY write error: %v", err)
				break
			}
		}
	}

	// Clean up
	cmd.Process.Kill()
}

func setTerminalSize(ptmx *os.File, cols, rows int) {
	size := struct {
		rows uint16
		cols uint16
		x    uint16
		y    uint16
	}{
		rows: uint16(rows),
		cols: uint16(cols),
	}
	
	syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), syscall.TIOCSWINSZ, uintptr(unsafe.Pointer(&size)))
}


