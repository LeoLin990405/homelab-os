// macos-smc-fanctl: Zero-dependency AppleSMC hardware fan telemetry & clamped boost controller.
// Safety invariants:
//   - Only supports: status | set auto | set boost | set max
//   - NEVER sets RPM below hardware min_rpm (F<n>Mn) or above hardware max_rpm (F<n>Mx)
//   - Dynamically detects key types (flt / fpe2 / ui8) and mode key casing (F0md vs F0Md)
//   - Supports Apple Silicon Ftst unlock/relock when present
// Build: clang -O2 -Wall -Wextra -framework IOKit -framework CoreFoundation smc_fanctl.c -o macos-smc-fanctl

#include <CoreFoundation/CoreFoundation.h>
#include <IOKit/IOKitLib.h>
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define KERNEL_INDEX_SMC 2
#define SMC_CMD_READ_BYTES 5
#define SMC_CMD_WRITE_BYTES 6
#define SMC_CMD_READ_INDEX 8
#define SMC_CMD_READ_KEYINFO 9

typedef struct {
    char major;
    char minor;
    char build;
    char reserved[1];
    uint16_t release;
} SMCKeyData_vers_t;

typedef struct {
    uint16_t version;
    uint16_t length;
    uint32_t cpuPLimit;
    uint32_t gpuPLimit;
    uint32_t memPLimit;
} SMCKeyData_pLimitData_t;

typedef struct {
    uint32_t dataSize;
    uint32_t dataType;
    char dataAttributes;
} SMCKeyData_keyInfo_t;

typedef uint8_t SMCBytes_t[32];

typedef struct {
    uint32_t key;
    SMCKeyData_vers_t vers;
    SMCKeyData_pLimitData_t pLimitData;
    SMCKeyData_keyInfo_t keyInfo;
    char result;
    char status;
    char data8;
    uint32_t data32;
    SMCBytes_t bytes;
} SMCKeyData_t;

_Static_assert(sizeof(SMCKeyData_t) == 80, "SMCKeyData_t must be 80 bytes");

typedef struct {
    char name[5];
    char type[5];
    uint32_t size;
    uint8_t attr;
    uint8_t bytes[32];
} KeyEntry;

static uint32_t str_to_key(const char *s) {
    return ((uint32_t)(uint8_t)s[0] << 24) |
           ((uint32_t)(uint8_t)s[1] << 16) |
           ((uint32_t)(uint8_t)s[2] << 8) |
           ((uint32_t)(uint8_t)s[3]);
}

static void key_to_str(uint32_t k, char out[5]) {
    out[0] = (char)((k >> 24) & 0xFF);
    out[1] = (char)((k >> 16) & 0xFF);
    out[2] = (char)((k >> 8) & 0xFF);
    out[3] = (char)(k & 0xFF);
    out[4] = '\0';
}

static kern_return_t smc_call(io_connect_t conn, SMCKeyData_t *in, SMCKeyData_t *out) {
    size_t in_size = sizeof(SMCKeyData_t);
    size_t out_size = sizeof(SMCKeyData_t);
    return IOConnectCallStructMethod(conn, KERNEL_INDEX_SMC, in, in_size, out, &out_size);
}

static int smc_read_index(io_connect_t conn, uint32_t idx, uint32_t *out_key) {
    SMCKeyData_t in, out;
    memset(&in, 0, sizeof(in));
    memset(&out, 0, sizeof(out));
    in.data8 = SMC_CMD_READ_INDEX;
    in.data32 = idx;
    if (smc_call(conn, &in, &out) == kIOReturnSuccess && out.result == 0) {
        *out_key = out.key;
        return 1;
    }
    return 0;
}

static int smc_read_keyinfo(io_connect_t conn, uint32_t key, KeyEntry *e) {
    memset(e, 0, sizeof(*e));
    key_to_str(key, e->name);
    SMCKeyData_t in, out;
    memset(&in, 0, sizeof(in));
    memset(&out, 0, sizeof(out));
    in.key = key;
    in.data8 = SMC_CMD_READ_KEYINFO;
    if (smc_call(conn, &in, &out) != kIOReturnSuccess || out.result != 0) {
        return 0;
    }
    e->size = out.keyInfo.dataSize;
    e->attr = (uint8_t)out.keyInfo.dataAttributes;
    key_to_str(out.keyInfo.dataType, e->type);
    return (e->size > 0 && e->size <= 32);
}

static int smc_read_entry(io_connect_t conn, uint32_t key, KeyEntry *e) {
    if (!smc_read_keyinfo(conn, key, e)) return 0;
    SMCKeyData_t in, out;
    memset(&in, 0, sizeof(in));
    memset(&out, 0, sizeof(out));
    in.key = key;
    in.keyInfo.dataSize = e->size;
    in.data8 = SMC_CMD_READ_BYTES;
    if (smc_call(conn, &in, &out) != kIOReturnSuccess || out.result != 0) {
        return 0;
    }
    memcpy(e->bytes, out.bytes, e->size);
    return 1;
}

static int smc_write_bytes(io_connect_t conn, uint32_t key, uint32_t size, const uint8_t *bytes) {
    if (size == 0 || size > 32) return 0;
    SMCKeyData_t in, out;
    memset(&in, 0, sizeof(in));
    memset(&out, 0, sizeof(out));
    in.key = key;
    in.keyInfo.dataSize = size;
    in.data8 = SMC_CMD_WRITE_BYTES;
    memcpy(in.bytes, bytes, size);
    return (smc_call(conn, &in, &out) == kIOReturnSuccess && out.result == 0);
}

static int decode_number(const KeyEntry *e, double *val) {
    if (strcmp(e->type, "ui8 ") == 0 && e->size == 1) {
        *val = (double)e->bytes[0];
        return 1;
    }
    if (strcmp(e->type, "ui16") == 0 && e->size == 2) {
        *val = (double)(((uint16_t)e->bytes[0] << 8) | e->bytes[1]);
        return 1;
    }
    if (strcmp(e->type, "ui32") == 0 && e->size == 4) {
        uint32_t v = ((uint32_t)e->bytes[0] << 24) | ((uint32_t)e->bytes[1] << 16) |
                     ((uint32_t)e->bytes[2] << 8) | e->bytes[3];
        *val = (double)v;
        return 1;
    }
    if (strcmp(e->type, "flt ") == 0 && e->size == 4) {
        float v = 0.0f;
        memcpy(&v, e->bytes, 4);
        if (!isfinite(v)) return 0;
        *val = (double)v;
        return 1;
    }
    if (strcmp(e->type, "fpe2") == 0 && e->size == 2) {
        uint16_t raw = ((uint16_t)e->bytes[0] << 8) | e->bytes[1];
        *val = raw / 4.0;
        return 1;
    }
    if (strcmp(e->type, "sp78") == 0 && e->size == 2) {
        int16_t raw = (int16_t)(((uint16_t)e->bytes[0] << 8) | e->bytes[1]);
        *val = raw / 256.0;
        return 1;
    }
    if (strcmp(e->type, "flag") == 0 && e->size == 1) {
        *val = (double)(e->bytes[0] ? 1 : 0);
        return 1;
    }
    return 0;
}

static int smc_write_number(io_connect_t conn, const char *name, double value) {
    KeyEntry e;
    uint32_t key = str_to_key(name);
    if (!smc_read_keyinfo(conn, key, &e)) return 0;
    uint8_t buf[32];
    memset(buf, 0, sizeof(buf));
    if (strcmp(e.type, "ui8 ") == 0 && e.size == 1) {
        int v = (int)llround(value);
        if (v < 0) v = 0;
        if (v > 255) v = 255;
        buf[0] = (uint8_t)v;
    } else if (strcmp(e.type, "flag") == 0 && e.size == 1) {
        buf[0] = (value != 0.0) ? 1 : 0;
    } else if (strcmp(e.type, "flt ") == 0 && e.size == 4) {
        float fv = (float)value;
        memcpy(buf, &fv, 4);
    } else if (strcmp(e.type, "fpe2") == 0 && e.size == 2) {
        int raw = (int)llround(value * 4.0);
        if (raw < 0) raw = 0;
        if (raw > 65535) raw = 65535;
        buf[0] = (uint8_t)((raw >> 8) & 0xFF);
        buf[1] = (uint8_t)(raw & 0xFF);
    } else if (strcmp(e.type, "ui16") == 0 && e.size == 2) {
        int raw = (int)llround(value);
        if (raw < 0) raw = 0;
        if (raw > 65535) raw = 65535;
        buf[0] = (uint8_t)((raw >> 8) & 0xFF);
        buf[1] = (uint8_t)(raw & 0xFF);
    } else {
        return 0;
    }
    return smc_write_bytes(conn, key, e.size, buf);
}

static double read_num_key(io_connect_t conn, const char *name, int *ok_out) {
    KeyEntry e;
    double v = 0.0;
    if (smc_read_entry(conn, str_to_key(name), &e) && decode_number(&e, &v)) {
        if (ok_out) *ok_out = 1;
        return v;
    }
    if (ok_out) *ok_out = 0;
    return 0.0;
}

static int open_smc(io_connect_t *out_conn) {
    io_service_t svc = IOServiceGetMatchingService(kIOMainPortDefault, IOServiceMatching("AppleSMC"));
    if (!svc) return 0;
    kern_return_t kr = IOServiceOpen(svc, mach_task_self(), 0, out_conn);
    IOObjectRelease(svc);
    return kr == kIOReturnSuccess;
}

static void print_status(io_connect_t conn) {
    int ok = 0;
    int fan_count = (int)read_num_key(conn, "FNum", &ok);
    if (!ok || fan_count < 0) fan_count = 0;
    if (fan_count > 8) fan_count = 8;

    // Sample CPU & battery temperatures
    double cpu_sum = 0.0, cpu_max = 0.0, bat_max = 0.0;
    int cpu_cnt = 0, bat_cnt = 0;
    KeyEntry count_entry;
    if (smc_read_entry(conn, str_to_key("#KEY"), &count_entry) && count_entry.size >= 4) {
        uint32_t total = ((uint32_t)count_entry.bytes[0] << 24) |
                         ((uint32_t)count_entry.bytes[1] << 16) |
                         ((uint32_t)count_entry.bytes[2] << 8) |
                         count_entry.bytes[3];
        for (uint32_t i = 0; i < total; i++) {
            uint32_t key = 0;
            if (!smc_read_index(conn, i, &key)) continue;
            char name[5];
            key_to_str(key, name);
            if (name[0] != 'T') continue;
            KeyEntry e;
            double v = 0.0;
            if (!smc_read_entry(conn, key, &e) || !decode_number(&e, &v)) continue;
            if (v < 10.0 || v > 120.0) continue;
            if (strncmp(name, "Tp", 2) == 0 || strncmp(name, "Tc", 2) == 0) {
                cpu_sum += v;
                if (cpu_cnt == 0 || v > cpu_max) cpu_max = v;
                cpu_cnt++;
            } else if (strncmp(name, "TB", 2) == 0) {
                if (bat_cnt == 0 || v > bat_max) bat_max = v;
                bat_cnt++;
            }
        }
    }

    printf("{\"ok\":true,\"fanCount\":%d,\"cpuAvg\":%.2f,\"cpuMax\":%.2f,\"batteryMax\":%.2f,\"fans\":[",
           fan_count,
           cpu_cnt > 0 ? (cpu_sum / cpu_cnt) : 0.0,
           cpu_cnt > 0 ? cpu_max : 0.0,
           bat_cnt > 0 ? bat_max : 0.0);

    for (int i = 0; i < fan_count; i++) {
        char k_ac[5], k_mn[5], k_mx[5], k_tg[5], k_md[5], k_dc[5];
        snprintf(k_ac, 5, "F%dAc", i);
        snprintf(k_mn, 5, "F%dMn", i);
        snprintf(k_mx, 5, "F%dMx", i);
        snprintf(k_tg, 5, "F%dTg", i);
        snprintf(k_md, 5, "F%dmd", i);
        snprintf(k_dc, 5, "F%dDc", i);

        int ok_ac = 0, ok_mn = 0, ok_mx = 0, ok_tg = 0, ok_md = 0, ok_dc = 0;
        double rpm = read_num_key(conn, k_ac, &ok_ac);
        double mn = read_num_key(conn, k_mn, &ok_mn);
        double mx = read_num_key(conn, k_mx, &ok_mx);
        double tg = read_num_key(conn, k_tg, &ok_tg);
        double md = read_num_key(conn, k_md, &ok_md);
        if (!ok_md) {
            snprintf(k_md, 5, "F%dMd", i);
            md = read_num_key(conn, k_md, &ok_md);
        }
        double dc = read_num_key(conn, k_dc, &ok_dc);

        if (i > 0) printf(",");
        printf("{\"id\":%d,\"rpm\":%.0f,\"minRpm\":%.0f,\"maxRpm\":%.0f,\"targetRpm\":%.0f,\"mode\":\"%s\",\"modeKey\":\"%s\",\"duty\":%.2f}",
               i, ok_ac ? rpm : 0.0, ok_mn ? mn : 0.0, ok_mx ? mx : 0.0, ok_tg ? tg : 0.0,
               (ok_md && (int)md != 0) ? "forced" : "auto",
               ok_md ? k_md : "",
               ok_dc ? dc : 0.0);
    }
    printf("]}\n");
}

static int apply_mode(io_connect_t conn, const char *mode) {
    int ok = 0;
    int fan_count = (int)read_num_key(conn, "FNum", &ok);
    if (!ok || fan_count <= 0) {
        fprintf(stderr, "{\"ok\":false,\"error\":\"no controllable fans found\"}\n");
        return 1;
    }
    if (fan_count > 8) fan_count = 8;

    int is_auto = (strcmp(mode, "auto") == 0);
    double ratio = 0.0;
    if (strcmp(mode, "boost") == 0) {
        ratio = 0.72;
    } else if (strcmp(mode, "max") == 0) {
        ratio = 0.95;
    } else if (!is_auto) {
        fprintf(stderr, "{\"ok\":false,\"error\":\"unsupported mode (allowed: auto, boost, max)\"}\n");
        return 2;
    }

    // Apple Silicon diagnostic fan unlock key (Ftst): unlock before forcing, relock on auto.
    KeyEntry ftst_info;
    int has_ftst = smc_read_keyinfo(conn, str_to_key("Ftst"), &ftst_info);
    if (!is_auto && has_ftst) {
        (void)smc_write_number(conn, "Ftst", 1.0);
    }

    int applied = 0;
    for (int i = 0; i < fan_count; i++) {
        char k_mn[5], k_mx[5], k_tg[5], k_md[5];
        snprintf(k_mn, 5, "F%dMn", i);
        snprintf(k_mx, 5, "F%dMx", i);
        snprintf(k_tg, 5, "F%dTg", i);
        snprintf(k_md, 5, "F%dmd", i);
        KeyEntry md_info;
        if (!smc_read_keyinfo(conn, str_to_key(k_md), &md_info)) {
            snprintf(k_md, 5, "F%dMd", i);
            if (!smc_read_keyinfo(conn, str_to_key(k_md), &md_info)) {
                continue;
            }
        }

        if (is_auto) {
            if (smc_write_number(conn, k_md, 0.0)) applied++;
            continue;
        }

        int ok_mn = 0, ok_mx = 0;
        double mn = read_num_key(conn, k_mn, &ok_mn);
        double mx = read_num_key(conn, k_mx, &ok_mx);
        if (!ok_mn || !ok_mx || mx <= mn || mn < 500.0) {
            continue;
        }
        // Strict hardware safety clamp: NEVER below min_rpm, NEVER above max_rpm.
        double target = mn + ratio * (mx - mn);
        if (target < mn) target = mn;
        if (target > mx) target = mx;

        if (smc_write_number(conn, k_md, 1.0) && smc_write_number(conn, k_tg, target)) {
            applied++;
        }
    }

    if (is_auto && has_ftst) {
        (void)smc_write_number(conn, "Ftst", 0.0);
    }

    if (applied == 0) {
        fprintf(stderr, "{\"ok\":false,\"error\":\"SMC write rejected (root privileges required)\"}\n");
        return 1;
    }
    print_status(conn);
    return 0;
}

int main(int argc, char **argv) {
    io_connect_t conn = 0;
    if (!open_smc(&conn)) {
        fprintf(stderr, "{\"ok\":false,\"error\":\"AppleSMC unavailable\"}\n");
        return 1;
    }

    int rc = 0;
    if (argc < 2 || strcmp(argv[1], "status") == 0) {
        print_status(conn);
    } else if (argc >= 3 && strcmp(argv[1], "set") == 0) {
        rc = apply_mode(conn, argv[2]);
    } else {
        fprintf(stderr, "{\"ok\":false,\"error\":\"usage: macos-smc-fanctl status | set <auto|boost|max>\"}\n");
        rc = 2;
    }
    IOServiceClose(conn);
    return rc;
}
