import unittest
from unittest.mock import Mock, call, patch

from scripts.release import metrics


class StopCollectorsTest(unittest.TestCase):
    def setUp(self):
        self.identifier = "a" * 64
        target = "b" * 64
        service = "airedale-api"
        self.run = Mock(id="c" * 24, project="synthetic", services=[service])
        self.run.wait_for = metrics.local.Run.wait_for.__get__(self.run)
        self.run.inspect.side_effect = [{
            "Id": self.identifier, "Name": "/synthetic-metrics-airedale-api",
            "Image": metrics.IMAGE["id"], "State": {"Running": True},
            "Config": {"Labels": {metrics.local.OWNER_LABEL: self.run.id,
                                  metrics.SERVICE_LABEL: service, metrics.TARGET_LABEL: target}},
            "HostConfig": {"NetworkMode": "container:" + target},
        }, metrics.local.LocalError("No such container")]

    def test_auto_remove_between_list_and_inspect(self):
        self.run.docker.side_effect = [self.identifier, "", self.identifier, ""]
        with patch.object(metrics.time, "sleep"):
            metrics.stop_collectors(self.run)
        self.run.inspect.assert_called_once_with("container", self.identifier)
        listing = call("ps", "-aq", "--no-trunc", "--filter", f"label={metrics.local.OWNER_LABEL}={self.run.id}",
                       "--filter", f"label={metrics.SERVICE_LABEL}")
        stop = call("stop", "--time", "10", self.identifier, label="停止本 run 觀測容器")
        self.assertEqual(self.run.docker.call_args_list, [listing, stop, listing, listing])

    def test_wrong_owner_blocks_stop(self):
        self.run.id = "d" * 24
        self.run.docker.return_value = self.identifier
        with self.assertRaisesRegex(metrics.local.LocalError, "所有權"):
            metrics.stop_collectors(self.run)
        self.run.docker.assert_called_once()

    def test_listing_failure_is_not_empty(self):
        self.run.docker.side_effect = [self.identifier, "", metrics.local.LocalError("ps failed")]
        with self.assertRaisesRegex(metrics.local.LocalError, "ps failed"):
            metrics.stop_collectors(self.run)

    def test_remaining_collector_times_out(self):
        self.run.docker.side_effect = [self.identifier, "", "e" * 64]
        with patch.object(metrics.time, "monotonic", side_effect=[0, 0, metrics.local.WAIT_SECONDS]), \
                patch.object(metrics.time, "sleep"), \
                self.assertRaisesRegex(metrics.local.LocalError, "未就緒"):
            metrics.stop_collectors(self.run)
