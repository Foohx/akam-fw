/* Host test of the IR LED of platforms/anyka-ak3918/ircut.c on a fake sysfs tree (IRCUT_SYSFS, set by the shell
 * test): the kernel LED class when /sys/class/leds/irled/brightness exists, else GPIO 70 exactly as before. */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#include "ircut.h"

static int fails;
#define CHECK(c, msg) do { if (c) printf("  ok   - %s\n", msg); else { printf("  FAIL - %s\n", msg); fails++; } } while (0)

#define ROOT IRCUT_SYSFS
#define P_LED ROOT "/class/leds/irled/brightness"
#define P_MAX ROOT "/class/leds/irled/max_brightness"
#define P_VAL ROOT "/class/gpio/gpio70/value"
#define P_DIR ROOT "/class/gpio/gpio70/direction"

static void put(const char *p, const char *v)
{
    FILE *f = fopen(p, "w");
    if (!f) { perror(p); exit(2); }
    fputs(v, f);
    fclose(f);
}

static void get(const char *p, char *out, size_t n)
{
    FILE *f = fopen(p, "r");
    out[0] = 0;
    if (f) { if (!fgets(out, (int)n, f)) out[0] = 0; fclose(f); }
}

static int is(const char *p, const char *v)
{
    char b[64];
    get(p, b, sizeof(b));
    return strcmp(b, v) == 0;
}

static void gpio_tree(void)
{
    put(P_VAL, "x");
    put(P_DIR, "x");
}

int main(void)
{
    char cmd[512];
    snprintf(cmd, sizeof(cmd), "mkdir -p %s/class/gpio/gpio65 %s/class/gpio/gpio66 %s/class/gpio/gpio70 %s/class/leds/irled",
             ROOT, ROOT, ROOT, ROOT);
    if (system(cmd) != 0) return 2;
    put(ROOT "/class/gpio/gpio65/direction", "x");
    put(ROOT "/class/gpio/gpio65/value", "x");
    put(ROOT "/class/gpio/gpio66/direction", "x");
    put(ROOT "/class/gpio/gpio66/value", "x");

    printf("GPIO 70 (no LED class)\n");
    gpio_tree();
    ircut_init();
    CHECK(is(P_DIR, "low"), "init drives GPIO 70 low through direction");
    CHECK(access(P_LED, F_OK) != 0, "no LED class file created");
    put(P_VAL, "x");
    ircut_switch(1);
    CHECK(is(P_VAL, "1"), "night lights GPIO 70");
    put(P_VAL, "x");
    ircut_ir_led_probe(1);
    CHECK(is(P_VAL, "0"), "probe darkens GPIO 70");
    CHECK(ircut_ir_led_probing() == 1, "the motion detection is told: probing while the IR LED is dark");
    put(P_VAL, "x");
    ircut_ir_led_probe(0);
    CHECK(is(P_VAL, "1"), "probe end relights GPIO 70");
    CHECK(ircut_ir_led_probing() == 0, "not probing after the probe");
    ircut_ir_led_probe(1);
    ircut_set_ir_led_allowed(0);
    CHECK(ircut_ir_led_probing() == 0, "IR LED off by setting: a probe changes nothing, not probing");
    ircut_set_ir_led_allowed(1);
    ircut_switch(0);
    ircut_ir_led_probe(1);
    CHECK(ircut_ir_led_probing() == 0, "day mode: a probe call changes nothing, not probing");
    ircut_ir_led_probe(0);
    ircut_switch(1);
    ircut_ir_led_probe(1);
    ircut_switch(1);
    CHECK(ircut_ir_led_probing() == 0, "a switch ends the probe");
    put(P_VAL, "x");
    ircut_set_ir_led_allowed(0);
    CHECK(is(P_VAL, "0"), "ir_led=off darkens GPIO 70 in the middle of a night");
    ircut_set_ir_led_allowed(1);
    put(P_VAL, "x");
    ircut_switch(0);
    CHECK(is(P_VAL, "0"), "day darkens GPIO 70");

    printf("LED class\n");
    gpio_tree();
    put(P_LED, "x");
    put(P_MAX, "255\n");
    ircut_init();
    CHECK(is(P_LED, "0"), "init darkens the class LED");
    CHECK(is(P_DIR, "x") && is(P_VAL, "x"), "GPIO 70 is not touched when the class exists");
    put(P_LED, "x");
    ircut_switch(1);
    CHECK(is(P_LED, "255"), "night writes max_brightness");
    CHECK(is(P_VAL, "x"), "GPIO 70 untouched at night");
    put(P_LED, "x");
    ircut_ir_led_probe(1);
    CHECK(is(P_LED, "0"), "probe darkens the class LED");
    put(P_LED, "x");
    ircut_ir_led_probe(0);
    CHECK(is(P_LED, "255"), "probe end relights the class LED");
    put(P_LED, "x");
    ircut_set_ir_led_allowed(0);
    CHECK(is(P_LED, "0"), "ir_led=off darkens the class LED in the middle of a night");
    ircut_set_ir_led_allowed(1);
    put(P_LED, "x");
    ircut_switch(0);
    CHECK(is(P_LED, "0"), "day darkens the class LED");

    put(P_MAX, "128");
    put(P_LED, "x");
    ircut_switch(1);
    CHECK(is(P_LED, "128"), "max_brightness without newline, other value");

    const char *bad[] = {"0\n", "abc\n", "", "-5\n"};
    for (unsigned i = 0; i < sizeof(bad) / sizeof(bad[0]); i++) {
        put(P_MAX, bad[i]);
        put(P_LED, "x");
        ircut_switch(1);
        CHECK(is(P_LED, "x"), "invalid max_brightness: the LED is not written");
    }
    put(P_MAX, "255");
    unlink(P_MAX);
    put(P_LED, "x");
    ircut_switch(1);
    CHECK(is(P_LED, "x"), "missing max_brightness: the LED is not written");

    printf("ircut led: %d failed\n", fails);
    return fails ? 1 : 0;
}
