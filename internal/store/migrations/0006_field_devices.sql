-- Each team's WPA key for the field access point. It never leaves the server
-- except to field staff, so it is not part of the public team record.
ALTER TABLE teams ADD COLUMN wpa_key TEXT NOT NULL DEFAULT '';

-- Field hardware settings as one JSON document, passwords included: FMS needs
-- them in plain text to log in to the devices.
CREATE TABLE field_devices (
    id       INTEGER PRIMARY KEY CHECK (id = 1),
    settings TEXT NOT NULL DEFAULT '{}'
);
INSERT INTO field_devices (id) VALUES (1);
