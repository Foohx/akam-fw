#pragma once

/* Print one-line build identity: build number, timestamp, git ref. */
void print_build_info(void);

/* Where the image build writes the release number on the 1080p (the APP partition is mounted at /usr/local). */
#define AKAM_VERSION_FILE_1080P "/usr/local/akam/VERSION"

/* The release number of the firmware ("0.2.0"), the one the control port, the API, ONVIF and MQTT report. Read once from
 * the VERSION file (release_version.h); "unknown" when it is missing or invalid. */
const char *firmware_version(void);

/* The build identity ("b<build>-<git>"), stable for the life of the process: the log line at start and GET fw.build. */
const char *firmware_build(void);
