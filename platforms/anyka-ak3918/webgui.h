#pragma once

/* Web settings GUI on port 8080 (webgui.c). Serves one embedded page and
 * proxies settings to the loopback control port (127.0.0.1:8091). Listening
 * only starts when /etc/config/akam/webui_pass exists (0600, one line);
 * without it the thread exits without opening a socket. */
void webgui_start(void);
