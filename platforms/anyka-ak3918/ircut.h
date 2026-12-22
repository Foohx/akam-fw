#pragma once

/* Initialize the IR cut filter and IR LED GPIOs.
 *
 * Same sequence as the stock firmware (night mode init, GPIO export, reset pulse).
 * Exports GPIO 65/66 (ircut solenoid) and GPIO 70 (IR LED), sets them to
 * day mode (visible-light pass), and fires the reset pulse once per boot
 * to home the solenoid.  Produces the characteristic two-click sound. */
int ircut_init(void);

/* Switch the IR-cut filter + IR LED to day (night=0) or night (night=1)
 * position at runtime. Called by night.c's auto day/night monitor after
 * ircut_init() has already run. */
void ircut_switch(int night);

/* night.ir_led policy mode: 0=off (LEDs dark in night mode too, the filter
 * still moves), 1=auto (LEDs follow night mode), 2=on (LEDs always lit, the
 * filter still follows night mode). Takes effect at once, also in the middle
 * of a night. Thread safe; may be called before ircut_init(). */
void ircut_set_ir_led_allowed(int mode);

/* 1 when the IR LEDs can light (night.ir_led=auto or on), 0 when off. */
int ircut_ir_led_allowed(void);

/* Ambient light probe of night.c: off=1 darkens the IR LEDs while the filter stays in the night position, off=0
 * gives them back. ircut_switch() ends any probe by itself. No effect in day mode. */
void ircut_ir_led_probe(int off);
/* 1 while a probe really darkens the IR LEDs (night mode, IR LEDs allowed, probe on): the picture changes without any mode switch (read by the motion detection). */
int ircut_ir_led_probing(void);
