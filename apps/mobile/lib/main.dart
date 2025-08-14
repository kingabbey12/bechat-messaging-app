import 'dart:convert';
import 'package:flutter/material.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:web_socket_channel/io.dart';

void main() {
  runApp(const BeChatApp());
}

class BeChatApp extends StatelessWidget {
  const BeChatApp({super.key});
  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'BeChat',
      theme: ThemeData(colorScheme: ColorScheme.fromSeed(seedColor: Colors.green), useMaterial3: true),
      home: const BeChatHome(),
    );
  }
}

class BeChatHome extends StatefulWidget {
  const BeChatHome({super.key});
  @override
  State<BeChatHome> createState() => _BeChatHomeState();
}

class _BeChatHomeState extends State<BeChatHome> {
  int _tab = 0;
  String? _userId;
  String? _displayName;

  @override
  void initState() {
    super.initState();
    _loadProfile();
  }

  Future<void> _loadProfile() async {
    final prefs = await SharedPreferences.getInstance();
    var uid = prefs.getString('userId');
    if (uid == null || uid.isEmpty) {
      uid = 'u${DateTime.now().millisecondsSinceEpoch % 100000}';
      await prefs.setString('userId', uid);
    }
    setState(() {
      _userId = uid;
      _displayName = prefs.getString('displayName') ?? 'BeChat user';
    });
  }

  @override
  Widget build(BuildContext context) {
    final screens = [
      ChatsScreen(currentUserId: _userId),
      const CallsScreen(),
      const StatusScreen(),
      SettingsScreen(currentUserId: _userId, displayName: _displayName, onChanged: (name) async {
        final prefs = await SharedPreferences.getInstance();
        await prefs.setString('displayName', name);
        setState(() { _displayName = name; });
      }),
    ];
    return Scaffold(
      appBar: AppBar(title: const Text('BeChat')),
      body: _userId == null ? const Center(child: CircularProgressIndicator()) : screens[_tab],
      bottomNavigationBar: NavigationBar(
        selectedIndex: _tab,
        onDestinationSelected: (i) => setState(() => _tab = i),
        destinations: const [
          NavigationDestination(icon: Icon(Icons.chat_bubble_outline), selectedIcon: Icon(Icons.chat_bubble), label: 'Chats'),
          NavigationDestination(icon: Icon(Icons.call_outlined), selectedIcon: Icon(Icons.call), label: 'Calls'),
          NavigationDestination(icon: Icon(Icons.camera_outlined), selectedIcon: Icon(Icons.camera_alt), label: 'Status'),
          NavigationDestination(icon: Icon(Icons.settings_outlined), selectedIcon: Icon(Icons.settings), label: 'Settings'),
        ],
      ),
    );
  }
}

class ChatsScreen extends StatefulWidget {
  final String? currentUserId;
  const ChatsScreen({super.key, required this.currentUserId});
  @override
  State<ChatsScreen> createState() => _ChatsScreenState();
}

class _ChatsScreenState extends State<ChatsScreen> {
  final List<_Conversation> _conversations = [];
  final TextEditingController _peerController = TextEditingController();
  final TextEditingController _server = TextEditingController(text: 'ws://127.0.0.1:8090/ws');

  void _newChat() {
    final me = widget.currentUserId;
    final peer = _peerController.text.trim();
    if (me == null || peer.isEmpty) return;
    
    // Check if this is a group chat (multiple user IDs separated by commas)
    final isGroup = peer.contains(',');
    final room = isGroup ? _groupRoom(peer.split(',').map((e) => e.trim()).where((e) => e.isNotEmpty).toList()..add(me)) : _dmRoom(me, peer);
    final title = isGroup ? _groupTitleFromRoom(room, me) : peer;
    
    setState(() {
      _conversations.insert(0, _Conversation(title: title, room: room));
      _peerController.clear();
    });
    
    Navigator.of(context).push(MaterialPageRoute(builder: (_) => ChatDetailScreen(
      title: title,
      room: room,
      me: me,
      serverUrl: _server.text.trim(),
    )));
    
    // If it's a group, show the group creation screen
    if (isGroup) {
      final navigatorContext = context;
      Future.delayed(const Duration(milliseconds: 300), () async {
        final result = await Navigator.of(navigatorContext).push(MaterialPageRoute(builder: (_) => GroupCreationScreen(
          room: room,
          initialTitle: title,
          currentUserId: widget.currentUserId!,
        )));
        if (!mounted) return;
        if (result != null && result is Map<String, dynamic>) {
          final name = result['name'] as String;
          setState(() {
            final i = _conversations.indexWhere((c) => c.room == room);
            if (i >= 0) _conversations[i] = _Conversation(title: name, room: room);
          });
        }
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return Column(children: [
      Padding(
        padding: const EdgeInsets.all(12),
        child: Row(children: [
          Expanded(child: TextField(controller: _peerController, decoration: const InputDecoration(labelText: 'Start chat with userId'))),
          const SizedBox(width: 8),
          FilledButton(onPressed: _newChat, child: const Text('Start')),
        ]),
      ),
      Padding(
        padding: const EdgeInsets.symmetric(horizontal: 12),
        child: TextField(controller: _server, decoration: const InputDecoration(labelText: 'Server (dev) WS URL')),
      ),
      const SizedBox(height: 8),
      Expanded(
        child: ListView.separated(
          itemCount: _conversations.length,
          separatorBuilder: (_, __) => const Divider(height: 1),
          itemBuilder: (context, index) {
            final c = _conversations[index];
            return ListTile(
              leading: const CircleAvatar(child: Icon(Icons.person)),
              title: Text(c.title),
              subtitle: Text(c.room),
              onTap: () {
                if (widget.currentUserId == null) return;
                Navigator.of(context).push(MaterialPageRoute(builder: (_) => ChatDetailScreen(
                  title: c.title,
                  room: c.room,
                  me: widget.currentUserId!,
                  serverUrl: _server.text.trim(),
                )));
              },
            );
          },
        ),
      ),
    ]);
  }
}

String _dmRoom(String a, String b) {
  final pair = [a, b]..sort();
  return 'dm:${pair[0]}_${pair[1]}';
}

String _groupRoom(List<String> members) {
  final sorted = members.toSet().toList()..sort();
  return 'grp:${sorted.join(',')}';
}

String _groupTitleFromRoom(String room, String me) {
  if (!room.startsWith('grp:')) return '';
  final members = room.substring(4).split(',').where((id) => id != me).toList();
  return members.isEmpty ? 'Group' : members.join(', ');
}

class _Conversation {
  final String title;
  final String room;
  _Conversation({required this.title, required this.room});
}

class ChatDetailScreen extends StatefulWidget {
  final String title;
  final String room;
  final String me;
  final String serverUrl;
  const ChatDetailScreen({super.key, required this.title, required this.room, required this.me, required this.serverUrl});
  @override
  State<ChatDetailScreen> createState() => _ChatDetailScreenState();
}

class _ChatDetailScreenState extends State<ChatDetailScreen> {
  final TextEditingController _text = TextEditingController();
  late final IOWebSocketChannel _channel;
  final List<_Msg> _messages = [];
  bool _joined = false;

  @override
  void initState() {
    super.initState();
    _channel = IOWebSocketChannel.connect(widget.serverUrl, pingInterval: const Duration(seconds: 30));
    _channel.sink.add(jsonEncode({'type':'join','room': widget.room,'userId': widget.me}));
    _channel.stream.listen((event) {
      try {
        final m = jsonDecode(event.toString()) as Map<String, dynamic>;
        if (m['type'] == 'joined') { setState(() => _joined = true); return; }
        if (m['type'] == 'message') {
          final msg = _Msg(userId: m['userId'] ?? '', text: m['text'] ?? '', ts: (m['ts'] ?? 0) as int);
          setState(() { _messages.add(msg); });
        }
      } catch (_) {
        // ignore non-JSON
      }
    });
  }

  @override
  void dispose() {
    _channel.sink.close();
    super.dispose();
  }

  List<String>? _getGroupMembers() {
    if (!widget.room.startsWith('grp:')) return null;
    final memberIds = widget.room.substring(4).split(',');
    return memberIds.where((id) => id.isNotEmpty).toList();
  }

  void _send() {
    final text = _text.text.trim();
    if (text.isEmpty || !_joined) return;
    final msg = {'type':'message','room': widget.room,'userId': widget.me,'text': text};
    _channel.sink.add(jsonEncode(msg));
    setState(() {
      _messages.add(_Msg(userId: widget.me, text: text, ts: DateTime.now().millisecondsSinceEpoch));
      _text.clear();
    });
  }

  @override
  Widget build(BuildContext context) {
    final isGroup = widget.room.startsWith('grp:');
    final members = isGroup ? _getGroupMembers() : null;
    
    return Scaffold(
      appBar: AppBar(title: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        Text(widget.title),
        if (isGroup && members != null) ...[
          const SizedBox(height: 4),
          SizedBox(
            height: 32,
            child: ListView.builder(
              scrollDirection: Axis.horizontal,
              itemCount: members.length,
              itemBuilder: (context, index) {
                final member = members[index];
                return Padding(
                  padding: const EdgeInsets.only(right: 8),
                  child: Chip(
                    label: Text(member, style: const TextStyle(fontSize: 12)),
                    backgroundColor: member == widget.me ? Colors.blue[100] : Colors.grey[200],
                    materialTapTargetSize: MaterialTapTargetSize.shrinkWrap,
                    visualDensity: VisualDensity.compact,
                  ),
                );
              },
            ),
          ),
        ],
      ])),
      body: Column(children: [
        Expanded(
          child: ListView.builder(
            padding: const EdgeInsets.all(12),
            itemCount: _messages.length,
            itemBuilder: (context, index) {
              final m = _messages[index];
              final isMe = m.userId == widget.me;
              return Align(
                alignment: isMe ? Alignment.centerRight : Alignment.centerLeft,
                child: Container(
                  margin: const EdgeInsets.symmetric(vertical: 4),
                  padding: const EdgeInsets.all(10),
                  decoration: BoxDecoration(
                    color: isMe ? Colors.green.shade100 : Colors.grey.shade200,
                    borderRadius: BorderRadius.circular(12),
                  ),
                  child: Text(m.text),
                ),
              );
            },
          ),
        ),
        SafeArea(
          child: Padding(
            padding: const EdgeInsets.all(8),
            child: Row(children: [
              Expanded(child: TextField(controller: _text, decoration: const InputDecoration(hintText: 'Message'))),
              const SizedBox(width: 8),
              IconButton(onPressed: _send, icon: const Icon(Icons.send)),
            ]),
          ),
        ),
      ]),
    );
  }
}

class _Msg {
  final String userId;
  final String text;
  final int ts;
  _Msg({required this.userId, required this.text, required this.ts});
}

class CallsScreen extends StatelessWidget {
  const CallsScreen({super.key});
  @override
  Widget build(BuildContext context) {
    return const Center(child: Text('Calls (coming soon)'));
  }
}

class StatusScreen extends StatelessWidget {
  const StatusScreen({super.key});
  @override
  Widget build(BuildContext context) {
    return const Center(child: Text('Status (coming soon)'));
  }
}

class SettingsScreen extends StatefulWidget {
  final String? currentUserId;
  final String? displayName;
  final ValueChanged<String> onChanged;
  const SettingsScreen({super.key, required this.currentUserId, required this.displayName, required this.onChanged});
  @override
  State<SettingsScreen> createState() => _SettingsScreenState();
}

class _SettingsScreenState extends State<SettingsScreen> {
  late final TextEditingController _name = TextEditingController(text: widget.displayName ?? 'BeChat user');
  @override
  Widget build(BuildContext context) {
    return ListView(
      padding: const EdgeInsets.all(16),
      children: [
        ListTile(title: const Text('User ID'), subtitle: Text(widget.currentUserId ?? '...')),
        const SizedBox(height: 8),
        TextField(controller: _name, decoration: const InputDecoration(labelText: 'Display name')),
        const SizedBox(height: 8),
        FilledButton(onPressed: () => widget.onChanged(_name.text.trim()), child: const Text('Save')),
      ],
    );
  }
}


class GroupCreationScreen extends StatefulWidget {
  final String room;
  final String initialTitle;
  final String currentUserId;
  
  const GroupCreationScreen({
    super.key,
    required this.room,
    required this.initialTitle,
    required this.currentUserId,
  });

  @override
  State<GroupCreationScreen> createState() => _GroupCreationScreenState();
}

class _GroupCreationScreenState extends State<GroupCreationScreen> {
  final _nameController = TextEditingController();
  final _memberController = TextEditingController();
  final List<String> _members = [];
  String? _error;

  @override
  void initState() {
    super.initState();
    _nameController.text = widget.initialTitle;
    // Parse existing members from room ID
    final memberIds = widget.room.substring(4).split(',');
    _members.addAll(memberIds.where((id) => id != widget.currentUserId));
  }

  @override
  void dispose() {
    _nameController.dispose();
    _memberController.dispose();
    super.dispose();
  }

  void _addMember() {
    final member = _memberController.text.trim();
    if (member.isEmpty) return;
    if (member == widget.currentUserId) {
      setState(() => _error = 'Cannot add yourself');
      return;
    }
    if (_members.contains(member)) {
      setState(() => _error = 'Member already added');
      return;
    }
    setState(() {
      _members.add(member);
      _memberController.clear();
      _error = null;
    });
  }

  void _removeMember(String member) {
    setState(() => _members.remove(member));
  }

  void _save() {
    final name = _nameController.text.trim();
    if (name.isEmpty) {
      setState(() => _error = 'Please enter a group name');
      return;
    }
    if (_members.isEmpty) {
      setState(() => _error = 'Please add at least one member');
      return;
    }
    Navigator.of(context).pop({
      'name': name,
      'members': _members,
    });
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Text('Create Group'),
        actions: [
          TextButton(
            onPressed: _save,
            child: const Text('Create'),
          ),
        ],
      ),
      body: Padding(
        padding: const EdgeInsets.all(16.0),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            TextField(
              controller: _nameController,
              decoration: const InputDecoration(
                labelText: 'Group Name',
                border: OutlineInputBorder(),
              ),
            ),
            const SizedBox(height: 24),
            const Text('Members:', style: TextStyle(fontSize: 16, fontWeight: FontWeight.bold)),
            const SizedBox(height: 8),
            Wrap(
              spacing: 8,
              children: _members.map((member) => Chip(
                label: Text(member),
                onDeleted: () => _removeMember(member),
                deleteIcon: const Icon(Icons.close, size: 18),
              )).toList(),
            ),
            const SizedBox(height: 16),
            Row(
              children: [
                Expanded(
                  child: TextField(
                    controller: _memberController,
                    decoration: const InputDecoration(
                      labelText: 'Add Member ID',
                      border: OutlineInputBorder(),
                    ),
                    onSubmitted: (_) => _addMember(),
                  ),
                ),
                const SizedBox(width: 8),
                ElevatedButton(
                  onPressed: _addMember,
                  child: const Text('Add'),
                ),
              ],
            ),
            if (_error != null) ...[
              const SizedBox(height: 16),
              Text(_error!, style: const TextStyle(color: Colors.red)),
            ],
            const SizedBox(height: 16),
            Text('Group ID: ${widget.room}', style: TextStyle(color: Colors.grey[600], fontSize: 12)),
          ],
        ),
      ),
    );
  }
}
