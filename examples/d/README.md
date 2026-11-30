# Device D · sensor fusion

D runs `gyrod` and `imud`. The gyro daemon publishes simulated angular
velocity to D's local broker. `imud` combines those samples with acceleration
read from B through D's broker, applies a complementary filter, and publishes
fused `imu.orientation` for C to read over mutually authenticated TCP/TLS.

The fusion is intentionally simple and illustrative: accelerometer tilt
corrects integrated gyro roll and pitch, while yaw is integrated from the
simulated Z-axis angular velocity. D withholds orientation when its acceleration
input is stale; this is not a calibrated navigation solution.

The [Docker smoke test](../README.md#run-the-complete-scenario) provisions the
B/D peer route and verifies the complete B-to-D-to-C sensor flow. Build D's
daemons from the repository root with `make -C examples/d build`.
