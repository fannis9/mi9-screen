"""Exercise the prompts without invoking sudo or changing firewall rules."""
import contextlib, io, runpy, unittest
from pathlib import Path
from unittest.mock import Mock,patch
helper=runpy.run_path(str(Path(__file__).resolve().parents[1]/'lan-allow'))['main']
class FirewallTest(unittest.TestCase):
    def check_tool(self,answers,rules='',socket=('1','1',None),failed=False):
        proc=Mock()
        proc.check_output.return_value=rules
        if failed:proc.run.side_effect=OSError('denied')
        fakes={'listener':Mock(side_effect=socket),'phone_address':lambda:'192.168.1.10',
               'probe':Mock(),'run':lambda *_:'192.168.1.10 dev wlan0 src 192.168.1.1','subprocess':proc}
        with patch.dict(helper.__globals__,fakes),patch('sys.argv',['lan-allow','192.168.1.1']),patch('os.geteuid',return_value=1000),patch('builtins.input',side_effect=answers),patch('signal.signal'),contextlib.redirect_stdout(io.StringIO()):
            if failed:
                with self.assertRaises(OSError):helper()
            else:helper()
        return proc
    def test_confirm(self):
        for answer in ['yes','YES','Y','是']:
            commands=self.check_tool(['',answer]).run.call_args_list
            self.assertEqual(len(commands),2)
            rule=commands[0].args[0]
            self.assertEqual(rule[2:],['allow','in','on','wlan0','proto','tcp','from','192.168.1.10','to','192.168.1.1','port','47193'])
            self.assertEqual(commands[1].args[0],rule[:2]+['delete']+rule[2:])
    def test_cancel(self):
        self.check_tool(['n']).check_output.assert_not_called()
    def test_preserve(self):
        self.check_tool(['yes'],'ufw allow 47193/tcp').run.assert_not_called()
    def test_failed_add(self):
        self.assertEqual(self.check_tool(['yes'],failed=True).run.call_count,1)
if __name__=='__main__':unittest.main()
